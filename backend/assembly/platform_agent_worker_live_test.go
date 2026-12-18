//go:build v1_live || v2_live

package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/assembly"
	assetsapi "bashart/backend/capability/assets/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
)

// workerPlatformGraph is the new-boundary fixture: the platform DB/Task/
// Identity/Billing graph is real, but the legacy Go Agent runtime is never
// attached. Agent data lives in a separate Node-owned SQLite file.
type workerPlatformGraph struct {
	ctx     context.Context
	graph   *assembly.Platform
	deps    assembly.PlatformDeps
	clock   *e2eClock
	db      *sql.DB
	objects *memObjects
	admin   identityapi.Session
	user    identityapi.Session
	other   identityapi.Session
}

func newWorkerPlatformGraph(t *testing.T) *workerPlatformGraph {
	t.Helper()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform-m1.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	platformDeps := assembly.PlatformDeps{Workbench: assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.Provider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "project", "critique", "drama", "agent"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "platform-m1-worker",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	}}
	platformDeps.DramaFFmpeg = os.Getenv("BASHART_DRAMA_FFMPEG")
	graph, err := assembly.BuildPlatform(platformDeps)
	if err != nil {
		t.Fatalf("BuildPlatform: %v", err)
	}
	admin, err := graph.Slice1.Identity.Register(ctx, "platform_admin", "platform_admin@example.com", "correct-horse", "Platform Admin")
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	user, err := graph.Slice1.Identity.Register(ctx, "platform_user", "platform_user@example.com", "correct-horse", "Platform User")
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	other, err := graph.Slice1.Identity.Register(ctx, "platform_other", "platform_other@example.com", "correct-horse", "Platform Other")
	if err != nil {
		t.Fatalf("register other user: %v", err)
	}
	return &workerPlatformGraph{ctx: ctx, graph: graph, deps: platformDeps, clock: clock, db: db, objects: objects, admin: admin, user: user, other: other}
}

func freeWorkerPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func (g *workerPlatformGraph) setIntPolicy(t *testing.T, key string, value int64) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	setting, ok, err := g.graph.Slice1.Policy.Get(g.ctx, key)
	if err != nil {
		t.Fatalf("policy get %s: %v", key, err)
	}
	expected := int64(0)
	if ok {
		expected = setting.Revision
	}
	if _, err := g.graph.Slice1.Policy.Set(g.ctx, g.admin.UserID, key, raw, expected); err != nil {
		t.Fatalf("policy set %s=%d revision=%d: %v", key, value, expected, err)
	}
}

func waitTCP(t *testing.T, addr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker private listener %s did not open: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func nodeCleanEnv() []string {
	out := make([]string, 0, len(os.Environ())+24)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "BASHART_AGENT_") {
			continue
		}
		out = append(out, item)
	}
	return out
}

func nodeWorkerEnv(goURL, agentDB, workRoot string, port int, platformToken, delegationKey, approvalKey string) []string {
	out := nodeCleanEnv()
	out = append(out,
		"BASHART_AGENT_PLATFORM_URL="+goURL,
		"BASHART_AGENT_PLATFORM_TOKEN="+platformToken,
		"BASHART_AGENT_DELEGATION_KEY="+delegationKey,
		"BASHART_AGENT_APPROVAL_KEY="+approvalKey,
		"BASHART_AGENT_SQLITE_PATH="+agentDB,
		"BASHART_AGENT_PRIVATE_HOST=127.0.0.1",
		fmt.Sprintf("BASHART_AGENT_PRIVATE_PORT=%d", port),
		"BASHART_AGENT_WORKER_ID=node-worker-1",
		"BASHART_AGENT_CONCURRENCY=1",
		"BASHART_AGENT_POLL_MS=50",
		"BASHART_AGENT_CLAIM_RETRY_MS=100",
		"BASHART_AGENT_LEASE_RENEW_MS=1000",
		"BASHART_AGENT_MAINTENANCE_INTERVAL_MS=1000",
		"BASHART_AGENT_DRAIN_MS=1000",
		"BASHART_AGENT_WORK_ROOT="+workRoot,
		"BASHART_AGENT_PLATFORM_TIMEOUT_MS=15000",
		"BASHART_AGENT_MODEL_TIMEOUT_MS=60000",
		"BASHART_AGENT_APPROVAL_TTL_MS=1800000",
		"BASHART_AGENT_CLOCK_SKEW_MS=5000",
	)
	return out
}

func openNodeAgentDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(path)))
	if err != nil {
		t.Fatalf("open Node Agent SQLite read-only: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestAgentWorkerBoundaryApprovedToolContinuation is the R02b V1 acceptance on
// the real new process boundary: Go public gateway/identity/platform/task/
// billing/model/tools/context authority, a Node-owned private management
// listener + Agent SQLite database, a real Pi Worker child, controlled model
// supplier and real Critique write tool. It proves the Go Agent tables stay
// empty while the Node Agent tables carry the run, approval, receipt and events.
func TestAgentWorkerBoundaryApprovedToolContinuation(t *testing.T) {
	g := newWorkerPlatformGraph(t)
	ctx := context.Background()
	// Go Task leases are issued from this graph clock while the Node worker
	// checks write deadlines against wall time. Keep the Task clock ahead of
	// wall time, but sign gateway/platform tokens with real time (cfg.Now).
	g.clock.Set(time.Now().UTC().Add(2 * time.Minute))

	reviewID := "worker-v1-review-target"
	var reviewValue atomic.Value
	reviewValue.Store(reviewID)
	var upstreamCalls, badUpstream atomic.Int32
	var sawToolResult atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			badUpstream.Add(1)
			http.Error(w, "unexpected upstream request", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			badUpstream.Add(1)
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var request struct {
			Messages []map[string]any `json:"messages"`
			Tools    []map[string]any `json:"tools"`
		}
		if err := json.Unmarshal(body, &request); err != nil || len(request.Messages) == 0 {
			badUpstream.Add(1)
			http.Error(w, "malformed model request", http.StatusBadRequest)
			return
		}
		hasToolResult := false
		for _, message := range request.Messages {
			if message["role"] == "tool" {
				hasToolResult = true
				if message["tool_call_id"] != "call_worker_v1_cancel" {
					badUpstream.Add(1)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if hasToolResult {
			sawToolResult.Store(true)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"V1 final after approved cancellation"},"finish_reason":"stop"}],"usage":{"prompt_tokens":15,"completion_tokens":7}}`)
			return
		}
		target, _ := reviewValue.Load().(string)
		args := fmt.Sprintf(`{"review_id":%q}`, target)
		_, _ = fmt.Fprintf(w,
			`{"choices":[{"message":{"content":"","tool_calls":[{"id":"call_worker_v1_cancel","type":"function","function":{"name":"critique.review.cancel","arguments":%s}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`,
			mustJSONString(args))
	}))
	t.Cleanup(upstream.Close)

	adminID, userID := g.admin.UserID, g.user.UserID
	channel, err := g.graph.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "V1 Agent Text Upstream", BaseURL: strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1), APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := g.graph.LogicalModel.Create(ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := g.graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "v1-agent-chat", ProviderModelKey: "v1-agent-chat",
		Capability: "text", Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	textModel, err := g.graph.LogicalModel.CreateModel(ctx, adminID, logicalmodelapi.LogicalModel{
		Code: "agent-text", Name: "V1 Agent Text", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 1,
	})
	if err != nil {
		t.Fatalf("create text model: %v", err)
	}
	revision, err := g.graph.LogicalModel.PublishRevision(ctx, adminID, textModel.ID, string(textSpec), "{}")
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := g.graph.LogicalModel.SavePriceSKU(ctx, adminID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "v1-agent-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 1, CachedTokenPriceMicrocredits: 1,
	}); err != nil {
		t.Fatalf("save text SKU: %v", err)
	}
	if _, err := g.graph.LogicalModel.SaveRoute(ctx, adminID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}
	if _, err := g.graph.Slice1.Billing.AdminGrant(ctx, adminID, userID, *big.NewInt(100_000_000), "V1 agent run"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	g.setIntPolicy(t, policysettingsapi.KeyTaskExecutionTimeoutSeconds, 30)

	imageBytes := miniPNG(t)
	resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "v1-agent-scope-image", TotalSize: int64(len(imageBytes)), Kind: "image",
		ObjectKey: "v1/agent-scope.png",
	}, imageBytes)
	if err != nil {
		t.Fatalf("upload scope image: %v", err)
	}
	asset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", "V1 agent scope", "image")
	if err != nil {
		t.Fatalf("create scope asset: %v", err)
	}
	version, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add scope asset version: %v", err)
	}
	now := g.clock.Now().UTC()
	if _, err := g.db.ExecContext(ctx, `INSERT INTO critique_review_jobs
 (id, owner_user_id, scope_type, scope_id, source_object_id, source_version, source_kind, input_fingerprint,
  rubric_version, intent_json, max_charge_microcredits, request_key, request_hash, status, revision,
  report_id, error_code, created_at, updated_at, finished_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		reviewID, userID, "asset", asset.ID, asset.ID, fmt.Sprintf("%d", version.Version), "image",
		"v1-fingerprint", "v1-rubric", "{}", int64(0), "", "", "pending", int64(1), "", "",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), ""); err != nil {
		t.Fatalf("seed pending critique review: %v", err)
	}

	nodePort := freeWorkerPort(t)
	nodeURL := fmt.Sprintf("http://127.0.0.1:%d", nodePort)
	const platformToken = "worker-v1-platform-token"
	const delegationKey = "worker-v1-delegation-key-32bytes!!"
	const approvalKey = "worker-v1-approval-key-32bytes!!!"
	workerCfg := assembly.AgentWorkerWiringConfig{
		NodeBaseURL: nodeURL, PlatformToken: platformToken, DelegationKey: delegationKey, ApprovalKey: approvalKey,
		ControlLeaseTTL: 120 * time.Second, ClockSkew: 5 * time.Second,
		DelegationTTL: 24 * time.Hour, ApprovalTTL: 30 * time.Minute,
		MaxSteps: 12, MaxTokensPerStep: 4096, MaxCostMicrocredits: 50000, ContextWindow: 131072,
		DefinitionID: "platform.agent", DefinitionVersion: 1, Now: time.Now,
	}
	if _, err := assembly.AttachAgentWorker(g.graph, g.deps, workerCfg); err != nil {
		t.Fatalf("AttachAgentWorker: %v", err)
	}
	server := httptest.NewServer(g.graph.Routes)
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 20 * time.Second}

	nodeBin := strings.TrimSpace(os.Getenv("BASHART_AGENT_NODE_BIN"))
	if nodeBin == "" {
		nodeBin = "node"
	}
	nodePath, err := exec.LookPath(nodeBin)
	if err != nil {
		t.Fatalf("V1 requires Node 22 on PATH (%s): %v", nodeBin, err)
	}
	script := v1WorkerScript(t)
	cli := filepath.Join(filepath.Dir(script), "store", "cli.js")
	if _, err := os.Stat(cli); err != nil {
		t.Fatalf("missing Node Agent store CLI %s: %v", cli, err)
	}
	agentDB := filepath.Join(t.TempDir(), "agent-node.sqlite")
	workRoot := filepath.Join(t.TempDir(), "worker")
	if err := os.MkdirAll(workRoot, 0o700); err != nil {
		t.Fatalf("create worker root: %v", err)
	}
	migrate := exec.Command(nodePath, cli, "up")
	migrate.Env = append(nodeCleanEnv(), "BASHART_AGENT_MIGRATION_SQLITE_PATH="+agentDB)
	if out, err := migrate.CombinedOutput(); err != nil {
		t.Fatalf("migrate Node Agent SQLite: %v\n%s", err, out)
	}

	node := exec.Command(nodePath, script)
	node.Env = nodeWorkerEnv(server.URL, agentDB, workRoot, nodePort, platformToken, delegationKey, approvalKey)
	node.Stdout = os.Stderr
	node.Stderr = os.Stderr
	if err := node.Start(); err != nil {
		t.Fatalf("start Node worker: %v", err)
	}
	workerDone := make(chan error, 1)
	go func() { workerDone <- node.Wait() }()
	t.Cleanup(func() {
		if node.Process != nil {
			_ = node.Process.Kill()
		}
		select {
		case <-workerDone:
		case <-time.After(5 * time.Second):
		}
	})
	waitTCP(t, fmt.Sprintf("127.0.0.1:%d", nodePort), 15*time.Second)

	accountBefore, err := g.graph.Slice1.Billing.Account(ctx, userID)
	if err != nil {
		t.Fatalf("account before: %v", err)
	}
	beforeAvailable := accountBefore.AvailableMicrocredits.Int64()
	beforeReserved := accountBefore.ReservedMicrocredits.Int64()
	if beforeReserved != 0 {
		t.Fatalf("account before run has existing reserved hold: %d", beforeReserved)
	}

	status, raw := v1JSON(t, client, http.MethodPost, server.URL+"/agent/conversations/messages", g.user.Token, map[string]any{
		"scope":           map[string]string{"type": "asset", "id": asset.ID},
		"idempotency_key": "worker-v1-send-1", "text": "请调用受控工具，然后给出结论。",
		"budget_microcredits": 50000, "queue_mode": "queue",
	})
	if status != http.StatusOK {
		t.Fatalf("first send = %d %s", status, raw)
	}
	var sent struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		RunID     string `json:"run_id"`
		Replayed  bool   `json:"replayed"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil || sent.SessionID == "" || sent.MessageID == "" || sent.RunID != "" || sent.Replayed {
		t.Fatalf("first send body = %s (err=%v); want session/message without run id", raw, err)
	}

	var runID string
	deadline := time.Now().Add(20 * time.Second)
	for runID == "" && time.Now().Before(deadline) {
		if code, pageRaw := v1JSON(t, client, http.MethodGet,
			server.URL+"/agent/sessions/"+sent.SessionID+"/runs", g.user.Token, nil); code == http.StatusOK {
			var page struct {
				Runs []struct {
					ID string `json:"id"`
				} `json:"runs"`
			}
			if json.Unmarshal(pageRaw, &page) == nil && len(page.Runs) > 0 {
				runID = page.Runs[0].ID
			}
		}
		if runID == "" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if runID == "" {
		t.Fatal("Node scheduler did not create a Run for the accepted first message")
	}

	sseCtx, sseCancel := context.WithTimeout(ctx, 30*time.Second)
	t.Cleanup(sseCancel)
	type sseResult struct {
		status int
		body   string
		err    error
	}
	sseDone := make(chan sseResult, 1)
	go func() {
		req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, server.URL+"/agent/runs/"+runID+"/events", nil)
		if err != nil {
			sseDone <- sseResult{err: err}
			return
		}
		req.Header.Set("Authorization", "Bearer "+g.user.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			sseDone <- sseResult{err: err}
			return
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		sseDone <- sseResult{status: resp.StatusCode, body: string(body), err: readErr}
	}()

	type runView struct {
		Run struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			LatestSeq  int64  `json:"latest_seq"`
			EventCount int    `json:"event_count"`
			Error      *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"run"`
		Approvals []struct {
			ID       string `json:"id"`
			RunID    string `json:"run_id"`
			ToolName string `json:"tool_name"`
			CallID   string `json:"call_id"`
			Status   string `json:"status"`
		} `json:"approvals"`
	}
	readRun := func() (runView, []byte, bool) {
		code, body := v1JSON(t, client, http.MethodGet, server.URL+"/agent/runs/"+runID, g.user.Token, nil)
		if code != http.StatusOK {
			return runView{}, body, false
		}
		var view runView
		if err := json.Unmarshal(body, &view); err != nil {
			return runView{}, body, false
		}
		return view, body, true
	}

	var approvalID string
	deadline = time.Now().Add(30 * time.Second)
	for approvalID == "" && time.Now().Before(deadline) {
		view, body, ok := readRun()
		if ok {
			if view.Run.Status == "succeeded" || view.Run.Status == "failed" || view.Run.Status == "canceled" {
				t.Fatalf("run reached terminal %q before approval: %s", view.Run.Status, body)
			}
			for _, approval := range view.Approvals {
				if approval.ToolName == "critique.review.cancel" && approval.Status == "pending" && approval.ID != "" {
					approvalID = approval.ID
				}
			}
		}
		if approvalID == "" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if approvalID == "" {
		t.Fatalf("no pending approval reached the new management edge (upstream calls=%d)", upstreamCalls.Load())
	}
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("upstream calls before approval = %d, want 1 (the model step only)", got)
	}
	var reviewStatus string
	if err := g.db.QueryRowContext(ctx, `SELECT status FROM critique_review_jobs WHERE id=?`, reviewID).Scan(&reviewStatus); err != nil {
		t.Fatalf("read review status before approval: %v", err)
	}
	if reviewStatus != "pending" {
		t.Fatalf("review side effect happened before approval: status=%q", reviewStatus)
	}

	decisionBody := map[string]string{"decision": "approve", "idempotency_key": "worker-v1-approval-1"}
	if code, body := v1JSON(t, client, http.MethodPost,
		server.URL+"/agent/approvals/"+approvalID+"/decide", g.user.Token, decisionBody); code != http.StatusOK {
		t.Fatalf("approve = %d %s", code, body)
	}
	if code, body := v1JSON(t, client, http.MethodPost,
		server.URL+"/agent/approvals/"+approvalID+"/decide", g.user.Token, decisionBody); code != http.StatusOK {
		t.Fatalf("idempotent approve replay = %d %s", code, body)
	}

	var final runView
	var finalRaw []byte
	deadline = time.Now().Add(30 * time.Second)
	for {
		view, body, ok := readRun()
		if ok && (view.Run.Status == "succeeded" || view.Run.Status == "failed" || view.Run.Status == "canceled") {
			final, finalRaw = view, body
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not reach terminal state: last=%s upstream_calls=%d", body, upstreamCalls.Load())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if final.Run.Status != "succeeded" {
		t.Fatalf("V1 run = %q body=%s upstream_calls=%d", final.Run.Status, finalRaw, upstreamCalls.Load())
	}
	if got := upstreamCalls.Load(); got != 2 {
		t.Fatalf("upstream calls = %d, want exactly two model steps", got)
	}
	if badUpstream.Load() != 0 {
		t.Fatalf("upstream observed %d malformed/unauthorized requests", badUpstream.Load())
	}
	if !sawToolResult.Load() {
		t.Fatal("second model step did not carry the tool result")
	}

	var sse sseResult
	select {
	case sse = <-sseDone:
	case <-time.After(10 * time.Second):
		t.Fatal("SSE stream did not close after terminal")
	}
	if sse.err != nil || sse.status != http.StatusOK {
		t.Fatalf("SSE stream = status %d err %v body=%s", sse.status, sse.err, sse.body)
	}
	for _, want := range []string{"event: snapshot", "event: tool_call", "event: tool_result", "event: text_delta", "event: terminal", `"status":"succeeded"`} {
		if !strings.Contains(sse.body, want) {
			t.Fatalf("SSE missing %q: %s", want, sse.body)
		}
	}
	for _, hidden := range []string{"control_task", "tool_batch", "checkpoint", "control_lease_release"} {
		if strings.Contains(sse.body, hidden) {
			t.Fatalf("SSE leaked internal event %q: %s", hidden, sse.body)
		}
	}
	blocks := strings.Split(strings.TrimSpace(sse.body), "\n\n")
	if len(blocks) < 2 || !strings.Contains(blocks[len(blocks)-1], "event: terminal") {
		t.Fatalf("SSE did not end with the terminal event: %s", sse.body)
	}

	if err := g.db.QueryRowContext(ctx, `SELECT status FROM critique_review_jobs WHERE id=?`, reviewID).Scan(&reviewStatus); err != nil || reviewStatus != "canceled" {
		t.Fatalf("approved review cancel side effect: status=%q err=%v", reviewStatus, err)
	}

	// Go authority facts: two settled model-step Tasks and one unbilled control
	// Task under the run, with the Go platform operation journal recording the
	// single approved tool execution.
	rows, err := g.db.QueryContext(ctx, `SELECT id, type, status, billing_order_id, operation, input_json FROM tasks WHERE user_id=? AND business_ref=? ORDER BY created_at, id`, userID, runID)
	if err != nil {
		t.Fatalf("list run tasks: %v", err)
	}
	type taskFact struct{ id, kind, status, orderID, operation, inputJSON string }
	var tasks []taskFact
	for rows.Next() {
		var f taskFact
		if err := rows.Scan(&f.id, &f.kind, &f.status, &f.orderID, &f.operation, &f.inputJSON); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		tasks = append(tasks, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	var controlTasks, modelTasks int
	var totalActual int64
	var stepIDs []string
	var controlTaskID string
	var modelTaskIDs []string
	for _, task := range tasks {
		switch task.kind {
		case "agent_run":
			controlTasks++
			controlTaskID = task.id
			if task.status != "succeeded" {
				t.Fatalf("control task not succeeded: %+v", task)
			}
		case "agent_model_step":
			modelTasks++
			var input struct {
				StepID string `json:"step_id"`
			}
			if err := json.Unmarshal([]byte(task.inputJSON), &input); err != nil || strings.TrimSpace(input.StepID) == "" {
				t.Fatalf("model task %s has no frozen step id: %q err=%v", task.id, task.inputJSON, err)
			}
			if task.status != "succeeded" || task.orderID == "" || task.operation == "" {
				t.Fatalf("model task incomplete: %+v", task)
			}
			var status string
			var reserved, actual, refunded int64
			if err := g.db.QueryRowContext(ctx, `SELECT status, reserved_microcredits, actual_microcredits, refunded_microcredits FROM billing_orders WHERE id=?`, task.orderID).Scan(&status, &reserved, &actual, &refunded); err != nil {
				t.Fatalf("billing order %s: %v", task.orderID, err)
			}
			if status != "settled" || actual <= 0 || reserved < actual || refunded != reserved-actual {
				t.Fatalf("model-step billing order = %s/%d/%d/%d, want settled positive actual", status, reserved, actual, refunded)
			}
			var settleRows int
			if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id=? AND entry_type='order_settle'`, task.orderID).Scan(&settleRows); err != nil || settleRows != 1 {
				t.Fatalf("order %s settle rows=%d err=%v, want 1", task.orderID, settleRows, err)
			}
			totalActual += actual
			stepIDs = append(stepIDs, input.StepID)
			modelTaskIDs = append(modelTaskIDs, task.id)
		}
	}
	if controlTasks != 1 || modelTasks != 2 || len(stepIDs) != 2 || stepIDs[0] == stepIDs[1] {
		t.Fatalf("task facts control=%d model=%d steps=%v tasks=%+v", controlTasks, modelTasks, stepIDs, tasks)
	}
	var journalRows int
	var journalKey string
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(idem_key) FROM agent_platform_operations WHERE owner_user_id=? AND run_id=? AND tool_name='critique.review.cancel' AND status='succeeded'`, userID, runID).Scan(&journalRows, &journalKey); err != nil || journalRows != 1 || journalKey == "" {
		t.Fatalf("Go platform operation journal rows=%d key=%q err=%v, want exactly one succeeded entry", journalRows, journalKey, err)
	}

	accountAfter, err := g.graph.Slice1.Billing.Account(ctx, userID)
	if err != nil {
		t.Fatalf("account after: %v", err)
	}
	afterAvailable := accountAfter.AvailableMicrocredits.Int64()
	afterReserved := accountAfter.ReservedMicrocredits.Int64()
	if beforeAvailable-afterAvailable != totalActual || afterReserved != 0 {
		t.Fatalf("balance delta = %d (before=%d after=%d reserved=%d), want exactly settled actual %d and zero hold",
			beforeAvailable-afterAvailable, beforeAvailable, afterAvailable, afterReserved, totalActual)
	}

	// Plan A removal: the platform DB no longer receives the historical Go
	// Agent migrations, so no legacy agent_* table exists there; the Node-owned
	// Agent SQLite file holds the durable run, approval, receipt and events.
	legacyTables := []string{
		"agent_sessions", "agent_session_queues", "agent_messages", "agent_send_requests",
		"agent_runs", "agent_run_snapshots", "agent_run_events", "agent_run_checkpoints",
		"agent_approvals", "agent_approval_decisions", "agent_receipts", "agent_memories",
	}
	for _, table := range legacyTables {
		var count int
		if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil {
			t.Fatalf("check legacy Go table %s absence: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("legacy Go table %s still exists in platform DB after Plan A removal", table)
		}
	}

	agentDBHandle := openNodeAgentDB(t, agentDB)
	var runStatus, releaseState, releaseStatus, controlState string
	var releaseAttempt, controlEpoch, controlFence int
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT status, control_release_state, control_release_status, control_release_attempt, control_epoch, control_fence, control_state FROM agent_runs WHERE id=? AND user_id=?`, runID, userID).
		Scan(&runStatus, &releaseState, &releaseStatus, &releaseAttempt, &controlEpoch, &controlFence, &controlState); err != nil {
		t.Fatalf("read Node run row: %v", err)
	}
	if runStatus != "succeeded" || releaseState != "released" || releaseStatus != "succeeded" || releaseAttempt < 1 || controlEpoch < 1 || controlFence < 1 {
		t.Fatalf("Node run control facts status=%q release=%q/%q attempts=%d epoch=%d fence=%d state=%q", runStatus, releaseState, releaseStatus, releaseAttempt, controlEpoch, controlFence, controlState)
	}
	var approvedRows, credentialRows, consumedRows int
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*), SUM(CASE WHEN credential<>'' THEN 1 ELSE 0 END), SUM(CASE WHEN consumed_at IS NOT NULL AND consumed_at<>'' THEN 1 ELSE 0 END) FROM agent_approvals WHERE run_id=? AND owner_user_id=? AND tool_name='critique.review.cancel' AND status='approved'`, runID, userID).
		Scan(&approvedRows, &credentialRows, &consumedRows); err != nil {
		t.Fatalf("read Node approval row: %v", err)
	}
	if approvedRows != 1 || credentialRows != 1 || consumedRows != 1 {
		t.Fatalf("Node approved/credential/consumed rows = %d/%d/%d, want 1/1/1", approvedRows, credentialRows, consumedRows)
	}
	var receiptRows int
	var operationKey string
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*), MIN(operation_key) FROM agent_receipts WHERE run_id=? AND owner_user_id=? AND tool_name='critique.review.cancel' AND status='succeeded'`, runID, userID).Scan(&receiptRows, &operationKey); err != nil || receiptRows != 1 || operationKey == "" {
		t.Fatalf("Node succeeded receipt rows=%d key=%q err=%v, want 1", receiptRows, operationKey, err)
	}

	eventRows, err := agentDBHandle.QueryContext(ctx, `SELECT seq, kind FROM agent_run_events WHERE run_id=? ORDER BY seq`, runID)
	if err != nil {
		t.Fatalf("list Node run events: %v", err)
	}
	var seqs []int64
	var kinds []string
	for eventRows.Next() {
		var seq int64
		var kind string
		if err := eventRows.Scan(&seq, &kind); err != nil {
			eventRows.Close()
			t.Fatal(err)
		}
		seqs = append(seqs, seq)
		kinds = append(kinds, kind)
	}
	if err := eventRows.Err(); err != nil {
		eventRows.Close()
		t.Fatal(err)
	}
	eventRows.Close()
	if len(seqs) == 0 || seqs[len(seqs)-1] != final.Run.LatestSeq || final.Run.EventCount != len(seqs) {
		t.Fatalf("Node event tail mismatch: seqs=%v latest=%d count=%d", seqs, final.Run.LatestSeq, final.Run.EventCount)
	}
	terminalCount := 0
	for i, kind := range kinds {
		if i > 0 && seqs[i] <= seqs[i-1] {
			t.Fatalf("Node event sequences not strictly ascending: %v", seqs)
		}
		if kind == "terminal" {
			terminalCount++
		}
	}
	if terminalCount != 1 || kinds[len(kinds)-1] != "terminal" {
		t.Fatalf("expected exactly one terminal event at the tail: kinds=%v", kinds)
	}

	// E3: real Go Task.InFlight -> Node RunOccupancy -> cleanup. Inject one
	// active control Task bound to this already-completed Run, then delete the
	// session through the real public API. All Agent evidence is resolved, so
	// only the Go Task occupancy keeps the soft-deleted session. Once the probe
	// Task is canceled, Node maintenance must purge it.
	ip, err := g.graph.Slice1.Identity.TaskPrincipal(ctx, userID)
	if err != nil {
		t.Fatalf("identity principal for E3 probe: %v", err)
	}
	caps := make([]string, 0, len(ip.Capabilities))
	for _, capability := range ip.Capabilities {
		caps = append(caps, string(capability))
	}
	taskPrincipal := taskapi.Principal{
		UserID: ip.UserID, SessionID: ip.SessionID, OwnerKind: ip.OwnerKind, Actor: ip.Actor,
		Role: ip.Role, Status: ip.Status, Capabilities: caps, IssuedAt: ip.IssuedAt, ExpiresAt: ip.ExpiresAt,
	}
	probeHandle, err := g.graph.Workbench.Task.SubmitControlLease(ctx, taskPrincipal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: userID}, ConsumerKind: "agent",
		BusinessRef: runID, OperationID: "e3-cleanup-probe", IdempotencyKey: "agent.run:e3-cleanup-probe:" + runID,
		Intent: taskapi.Intent{Capability: "agent.run", Operation: "run"},
	})
	if err != nil || strings.TrimSpace(probeHandle.TaskID) == "" {
		t.Fatalf("submit E3 occupancy probe task: handle=%+v err=%v", probeHandle, err)
	}
	delStatus, delBody := v1JSON(t, client, http.MethodDelete, server.URL+"/agent/sessions/"+sent.SessionID, g.user.Token, nil)
	if delStatus != http.StatusOK {
		t.Fatalf("delete session with in-flight Task = %d %s", delStatus, delBody)
	}
	var deletedAt sql.NullString
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT deleted_at FROM agent_sessions WHERE id=? AND user_id=?`, sent.SessionID, userID).Scan(&deletedAt); err != nil {
		t.Fatalf("E3: soft-deleted session missing while task in-flight: %v", err)
	}
	if !deletedAt.Valid || strings.TrimSpace(deletedAt.String) == "" {
		t.Fatalf("E3: session deleted_at=%v, want soft-deleted marker while in-flight Task retains evidence", deletedAt)
	}
	if _, err := g.graph.Workbench.Task.CancelTask(ctx, taskPrincipal, probeHandle.TaskID, "E3 occupancy released"); err != nil {
		t.Fatalf("cancel E3 probe task: %v", err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		var retained int
		if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_sessions WHERE id=? AND user_id=?`, sent.SessionID, userID).Scan(&retained); err != nil {
			t.Fatalf("E3: read session after occupancy release: %v", err)
		}
		if retained == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("E3: cleanup did not purge session after Task occupancy released (rows=%d)", retained)
		}
		time.Sleep(100 * time.Millisecond)
	}
	var retainedMessages, retainedRuns, retainedEvents int
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_messages WHERE session_id=?`, sent.SessionID).Scan(&retainedMessages); err != nil {
		t.Fatal(err)
	}
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_runs WHERE session_id=?`, sent.SessionID).Scan(&retainedRuns); err != nil {
		t.Fatal(err)
	}
	if err := agentDBHandle.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_run_events WHERE run_id=?`, runID).Scan(&retainedEvents); err != nil {
		t.Fatal(err)
	}
	if retainedMessages != 0 || retainedRuns != 0 || retainedEvents != 0 {
		t.Fatalf("E3: cleanup left Agent rows messages=%d runs=%d events=%d, want zero", retainedMessages, retainedRuns, retainedEvents)
	}

	t.Logf("R02b V1 evidence: session=%s run=%s steps=%v approval=%s nodeOperation=%s goOperation=%s controlTask=%s modelTasks=%v upstreamCalls=%d balanceDelta=%d eventSeqs=%v eventKinds=%v goAgentTables=0 release=%s/%d e3ProbeTask=%s e3SoftDeleteRetained=true e3CleanupPurged=true",
		sent.SessionID, runID, stepIDs, approvalID, operationKey, journalKey, controlTaskID, modelTaskIDs, upstreamCalls.Load(), totalActual, seqs, kinds, releaseStatus, releaseAttempt, probeHandle.TaskID)
}

func v1WorkerScript(t *testing.T) string {
	t.Helper()
	script := strings.TrimSpace(os.Getenv("BASHART_AGENT_NODE_SCRIPT"))
	if script == "" {
		script = filepath.Join("..", "agent", "dist", "src", "server.js")
	}
	abs, err := filepath.Abs(script)
	if err != nil {
		t.Fatalf("resolve worker script: %v", err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Fatalf("V1/V2 requires the built TypeScript worker at %s (set BASHART_AGENT_NODE_SCRIPT): %v", abs, err)
	}
	return abs
}

func v1JSON(t *testing.T, client *http.Client, method, target, token string, payload any) (int, []byte) {
	t.Helper()
	var body io.Reader
	switch value := payload.(type) {
	case nil:
	case string:
		body = strings.NewReader(value)
	case []byte:
		body = bytes.NewReader(value)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, target, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, target, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, target, err)
	}
	return resp.StatusCode, raw
}
