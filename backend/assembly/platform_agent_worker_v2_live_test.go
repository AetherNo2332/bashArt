//go:build v2_live

package assembly_test

import (
	"bufio"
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/assembly"
	assetsapi "bashart/backend/capability/assets/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// redisKV is the test's shared multi-instance KV backed by a real Redis
// container (BASHART_TEST_REDIS_ADDR). It implements the small Slice1 KV seam;
// each call uses a short-lived connection so both Go platform instances truly
// share external state rather than process memory.
type redisKV struct{ addr string }

func (r *redisKV) exec(ctx context.Context, args ...string) (any, error) {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	var out bytes.Buffer
	fmt.Fprintf(&out, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&out, "$%d\r\n%s\r\n", len(arg), arg)
	}
	if _, err := conn.Write(out.Bytes()); err != nil {
		return nil, err
	}
	return readResp(bufio.NewReader(conn))
}

func readResp(reader *bufio.Reader) (any, error) {
	prefix, err := reader.ReadByte()
	if err != nil {
		return nil, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	switch prefix {
	case '+', '-':
		if prefix == '-' {
			return nil, fmt.Errorf("redis: %s", line)
		}
		return line, nil
	case ':':
		return strconv.ParseInt(line, 10, 64)
	case '$':
		n, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		items := make([]any, 0, n)
		for i := 0; i < n; i++ {
			item, err := readResp(reader)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	default:
		return nil, fmt.Errorf("redis: unexpected reply prefix %q", prefix)
	}
}

func (r *redisKV) Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	reply, err := r.exec(ctx, "INCRBY", key, strconv.FormatInt(delta, 10))
	if err != nil {
		return 0, err
	}
	if ttl > 0 {
		if _, err := r.exec(ctx, "EXPIRE", key, strconv.Itoa(int((ttl+time.Second-1)/time.Second))); err != nil {
			return 0, err
		}
	}
	n, _ := reply.(int64)
	return n, nil
}

func (r *redisKV) Remember(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ms := int((ttl + time.Millisecond - 1) / time.Millisecond)
	reply, err := r.exec(ctx, "SET", key, "1", "NX", "PX", strconv.Itoa(ms))
	if err != nil {
		return false, err
	}
	return reply != nil, nil
}

func (r *redisKV) Lease(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	ms := int((ttl + time.Millisecond - 1) / time.Millisecond)
	reply, err := r.exec(ctx, "SET", key, "1", "NX", "PX", strconv.Itoa(ms))
	if err != nil {
		return nil, false, err
	}
	if reply == nil {
		return nil, false, nil
	}
	return func() error {
		_, err := r.exec(context.Background(), "DEL", key)
		return err
	}, true, nil
}

func (r *redisKV) Get(ctx context.Context, key string) (string, bool, error) {
	reply, err := r.exec(ctx, "GET", key)
	if err != nil {
		return "", false, err
	}
	if reply == nil {
		return "", false, nil
	}
	text, ok := reply.(string)
	return text, ok, nil
}

func (r *redisKV) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	args := []string{"SET", key, value}
	if ttl > 0 {
		args = append(args, "PX", strconv.Itoa(int((ttl+time.Millisecond-1)/time.Millisecond)))
	}
	_, err := r.exec(ctx, args...)
	return err
}

func (r *redisKV) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := r.exec(ctx, append([]string{"DEL"}, keys...)...)
	return err
}

func (r *redisKV) Publish(ctx context.Context, channel, payload string) error {
	_, err := r.exec(ctx, "PUBLISH", channel, payload)
	return err
}

// faultProxy forwards Node platform calls to one Go instance. When armed for
// the current worker, the first tools/invoke is allowed to complete on Go and
// its response is discarded while the Node-side connection is dropped. This is
// the receipt-gap fault: the business effect and Go journal commit exist, but
// Node must reconcile through tools/result and must not re-invoke the tool.
type faultProxy struct {
	target string
	server *httptest.Server
	mu     sync.Mutex
	worker string
	fired  atomic.Bool
}

func newFaultProxy(target string) *faultProxy {
	p := &faultProxy{target: target}
	p.server = httptest.NewServer(http.HandlerFunc(p.handle))
	return p
}

func (p *faultProxy) arm(workerID string) {
	p.mu.Lock()
	p.worker = workerID
	p.mu.Unlock()
}

func (p *faultProxy) handle(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	shouldDrop := p.worker != "" && !p.fired.Load() && r.Method == http.MethodPost &&
		strings.HasSuffix(r.URL.Path, "/internal/platform/agent/v1/tools/invoke")
	if shouldDrop && p.fired.CompareAndSwap(false, true) {
		// keep shouldDrop true; only one response is dropped
	} else {
		shouldDrop = false
	}
	p.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	req, err := http.NewRequestWithContext(r.Context(), r.Method, p.target+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, "proxy", http.StatusBadGateway)
		return
	}
	for name, values := range r.Header {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "proxy", http.StatusBadGateway)
		return
	}
	if shouldDrop {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if hijacker, ok := w.(http.Hijacker); ok {
			if conn, _, hijackErr := hijacker.Hijack(); hijackErr == nil {
				_ = conn.Close()
				return
			}
		}
		http.Error(w, "proxy drop", http.StatusBadGateway)
		return
	}
	for name, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	_ = resp.Body.Close()
}

type v2Node struct {
	name     string
	workerID string
	port     int
	cmd      *exec.Cmd
	done     chan error
}

func (n *v2Node) kill(t *testing.T) {
	t.Helper()
	if n.cmd != nil && n.cmd.Process != nil {
		_ = n.cmd.Process.Kill()
	}
	select {
	case <-n.done:
	case <-time.After(5 * time.Second):
	}
}

func v2NodeEnv(dsn, schema, workRoot, platformURL string, port int, workerID, token, delegationKey, approvalKey string) []string {
	out := nodeCleanEnv()
	out = append(out,
		"BASHART_AGENT_PLATFORM_URL="+platformURL,
		"BASHART_AGENT_PLATFORM_TOKEN="+token,
		"BASHART_AGENT_DELEGATION_KEY="+delegationKey,
		"BASHART_AGENT_APPROVAL_KEY="+approvalKey,
		"BASHART_AGENT_DB_URL="+dsn,
		"BASHART_AGENT_DB_SCHEMA="+schema,
		"BASHART_AGENT_PRIVATE_HOST=127.0.0.1",
		fmt.Sprintf("BASHART_AGENT_PRIVATE_PORT=%d", port),
		"BASHART_AGENT_WORKER_ID="+workerID,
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
		"BASHART_AGENT_CLOCK_SKEW_MS=500",
	)
	return out
}

// v2ControlInflight calls the real Go E3 occupancy endpoint with the service
// token and contract version. An optional delegation is omitted (the endpoint
// is service-token only; Node's PlatformClient uses the same shape).
func v2ControlInflight(t *testing.T, baseURL, platformToken, owner, runID string) bool {
	t.Helper()
	body := fmt.Sprintf(`{"owner_user_id":%q,"run_id":%q}`, owner, runID)
	req, err := http.NewRequest(http.MethodPost, baseURL+"/internal/platform/agent/v1/control/inflight", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Bashart-Agent-Contract-Version", "1")
	req.Header.Set("Authorization", "Bearer "+platformToken)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("control/inflight: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("control/inflight status=%d body=%s", resp.StatusCode, raw)
	}
	var out struct {
		InFlight bool `json:"in_flight"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("control/inflight body=%s err=%v", raw, err)
	}
	return out.InFlight
}

// v2RunStaleProbe opens the shared Agent PG schema with the old worker guard
// and attempts one guarded append. The store must return lease_lost and write
// no row after the fenced takeover.
func v2RunStaleProbe(t *testing.T, nodePath, probePath, dsn, schema, workerID string, fence, epoch int64, owner, runID string) {
	t.Helper()
	cmd := exec.Command(nodePath, probePath, workerID, strconv.FormatInt(fence, 10), strconv.FormatInt(epoch, 10), owner, runID)
	cmd.Env = append(nodeCleanEnv(),
		"NODE_NO_WARNINGS=1",
		"BASHART_AGENT_DB_URL="+dsn,
		"BASHART_AGENT_DB_SCHEMA="+schema,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stale-guard probe failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), `"result":"lease_lost"`) {
		t.Fatalf("stale-guard probe did not return lease_lost: %s", out)
	}
}

func readSSEPartial(t *testing.T, baseURL, token, runID, stopSubstring string, timeout time.Duration) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/agent/runs/"+runID+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open partial SSE: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("partial SSE status=%d body=%s", resp.StatusCode, body)
	}
	reader := bufio.NewReader(resp.Body)
	var buf strings.Builder
	for {
		line, readErr := reader.ReadString('\n')
		buf.WriteString(line)
		if strings.Contains(buf.String(), stopSubstring) {
			break
		}
		if readErr != nil {
			t.Fatalf("partial SSE ended before %q: err=%v body=%s", stopSubstring, readErr, buf.String())
		}
	}
	lastID := ""
	for _, line := range strings.Split(buf.String(), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "id: ") {
			lastID = strings.TrimSpace(strings.TrimPrefix(line, "id: "))
		}
	}
	return buf.String(), lastID
}

func parseSSEIDs(body string) ([]int64, string) {
	var ids []int64
	lastEvent := ""
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "id: ") {
			if id, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "id: ")), 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
		if strings.HasPrefix(line, "event: ") {
			lastEvent = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
		}
	}
	return ids, lastEvent
}

// TestAgentWorkerV2TwoInstancesTakeoverAndFaults is the R02b V2 acceptance:
// two independently assembled Go platform instances share isolated PG17 and
// real Redis; two Node Pi workers share the dedicated Agent PG schema. It
// exercises two-replica contention, a broken/reconnected SSE stream, worker
// death before approval with fenced takeover by the survivor, a receipt-gap
// drop after Go applied the approved tool effect (reconciled via tools/result
// without re-invocation), exactly-once settlement, and suspended-owner write
// refusal.
func TestAgentWorkerV2TwoInstancesTakeoverAndFaults(t *testing.T) {
	ctx := context.Background()
	dsn := strings.TrimSpace(os.Getenv("BASHART_TEST_PG_DSN"))
	redisAddr := strings.TrimSpace(os.Getenv("BASHART_TEST_REDIS_ADDR"))
	if dsn == "" || redisAddr == "" {
		t.Fatal("v2_live requires BASHART_TEST_PG_DSN and BASHART_TEST_REDIS_ADDR")
	}
	dbA, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	dbA.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = dbA.Close() })
	dbB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	dbB.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = dbB.Close() })
	if err := migrations.ApplyDialect(ctx, dbA, "postgres"); err != nil {
		t.Fatalf("apply platform migrations on PG: %v", err)
	}

	agentSchema := fmt.Sprintf("agent_v2_%d_%x", os.Getpid(), time.Now().UnixNano())
	if _, err := dbA.ExecContext(ctx, "CREATE SCHEMA "+agentSchema); err != nil {
		t.Fatalf("create Agent schema: %v", err)
	}
	t.Cleanup(func() { _, _ = dbA.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+agentSchema+" CASCADE") })

	// V2 exercises real lease expiry/takeover, so both Go instances and the
	// running Task generator use the real advancing wall clock (Node uses the
	// same wall clock; the 500ms/1s skew bounds cover scheduling jitter).
	nowFn := func() time.Time { return time.Now().UTC() }
	kv := &redisKV{addr: redisAddr}
	newID := slice2ASeqIDs()
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	makeDeps := func(db *sql.DB, workerID string) assembly.PlatformDeps {
		deps := assembly.PlatformDeps{Workbench: assembly.WorkbenchDeps{
			Slice1: assembly.Slice1Deps{
				DB: db, SQLDialect: "postgres", KV: kv, Now: nowFn, NewID: newID,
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
			WorkerID:                    workerID,
			WorkerLease:                 10 * time.Minute,
			PollInterval:                time.Millisecond,
			PollTimeout:                 30 * time.Second,
		}}
		deps.DramaFFmpeg = "ffmpeg"
		return deps
	}
	depsA := makeDeps(dbA, "platform-v2-worker-a")
	depsB := makeDeps(dbB, "platform-v2-worker-b")
	graphA, err := assembly.BuildPlatform(depsA)
	if err != nil {
		t.Fatalf("BuildPlatform A: %v", err)
	}
	graphB, err := assembly.BuildPlatform(depsB)
	if err != nil {
		t.Fatalf("BuildPlatform B: %v", err)
	}
	admin, err := graphA.Slice1.Identity.Register(ctx, "platform_admin", "platform_admin@example.com", "correct-horse", "Platform Admin")
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	user, err := graphA.Slice1.Identity.Register(ctx, "platform_user", "platform_user@example.com", "correct-horse", "Platform User")
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	adminID, userID := admin.UserID, user.UserID

	// Controlled model supplier: first step emits one real Critique cancel call,
	// second step observes the reconciled tool result and finishes.
	reviewID := "worker-v2-review-target"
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
				if message["tool_call_id"] != "call_worker_v2_cancel" {
					badUpstream.Add(1)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if hasToolResult {
			sawToolResult.Store(true)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"V2 final after takeover and reconciliation"},"finish_reason":"stop"}],"usage":{"prompt_tokens":15,"completion_tokens":7}}`)
			return
		}
		target, _ := reviewValue.Load().(string)
		args := fmt.Sprintf(`{"review_id":%q}`, target)
		_, _ = fmt.Fprintf(w,
			`{"choices":[{"message":{"content":"","tool_calls":[{"id":"call_worker_v2_cancel","type":"function","function":{"name":"critique.review.cancel","arguments":%s}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`,
			mustJSONString(args))
	}))
	t.Cleanup(upstream.Close)

	channel, err := graphA.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "V2 Agent Text Upstream", BaseURL: strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1), APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := graphA.LogicalModel.Create(ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := graphA.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "v2-agent-chat", ProviderModelKey: "v2-agent-chat",
		Capability: "text", Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	textModel, err := graphA.LogicalModel.CreateModel(ctx, adminID, logicalmodelapi.LogicalModel{
		Code: "agent-text", Name: "V2 Agent Text", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 1,
	})
	if err != nil {
		t.Fatalf("create text model: %v", err)
	}
	revision, err := graphA.LogicalModel.PublishRevision(ctx, adminID, textModel.ID, string(textSpec), "{}")
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := graphA.LogicalModel.SavePriceSKU(ctx, adminID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "v2-agent-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 1, CachedTokenPriceMicrocredits: 1,
	}); err != nil {
		t.Fatalf("save text SKU: %v", err)
	}
	if _, err := graphA.LogicalModel.SaveRoute(ctx, adminID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}
	if _, err := graphA.Slice1.Billing.AdminGrant(ctx, adminID, userID, *big.NewInt(100_000_000), "V2 agent run"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	// Set the timeout policy through the real policy module shared by both graphs.
	rawPolicy, _ := json.Marshal(int64(30))
	setting, ok, err := graphA.Slice1.Policy.Get(ctx, policysettingsapi.KeyTaskExecutionTimeoutSeconds)
	if err != nil {
		t.Fatal(err)
	}
	expected := int64(0)
	if ok {
		expected = setting.Revision
	}
	if _, err := graphA.Slice1.Policy.Set(ctx, adminID, policysettingsapi.KeyTaskExecutionTimeoutSeconds, rawPolicy, expected); err != nil {
		t.Fatalf("set task timeout policy: %v", err)
	}

	imageBytes := miniPNG(t)
	resource, err := graphA.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "v2-agent-scope-image", TotalSize: int64(len(imageBytes)), Kind: "image",
		ObjectKey: "v2/agent-scope.png",
	}, imageBytes)
	if err != nil {
		t.Fatalf("upload scope image: %v", err)
	}
	asset, err := graphA.Slice1.Assets.Create(ctx, userID, "", "V2 agent scope", "image")
	if err != nil {
		t.Fatalf("create scope asset: %v", err)
	}
	version, err := graphA.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add scope asset version: %v", err)
	}
	now := nowFn()
	if _, err := dbA.ExecContext(ctx, `INSERT INTO critique_review_jobs
 (id, owner_user_id, scope_type, scope_id, source_object_id, source_version, source_kind, input_fingerprint,
  rubric_version, intent_json, max_charge_microcredits, request_key, request_hash, status, revision,
  report_id, error_code, created_at, updated_at, finished_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		reviewID, userID, "asset", asset.ID, asset.ID, fmt.Sprintf("%d", version.Version), "image",
		"v2-fingerprint", "v2-rubric", "{}", int64(0), "", "", "pending", int64(1), "", "",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), ""); err != nil {
		t.Fatalf("seed pending critique review: %v", err)
	}

	nodePortA := freeWorkerPort(t)
	nodePortB := freeWorkerPort(t)
	const platformToken = "worker-v2-platform-token"
	const delegationKey = "worker-v2-delegation-key-32bytes"
	const approvalKey = "worker-v2-approval-key-32bytes!!"
	workerCfgA := assembly.AgentWorkerWiringConfig{
		NodeBaseURL: fmt.Sprintf("http://127.0.0.1:%d", nodePortA), PlatformToken: platformToken,
		DelegationKey: delegationKey, ApprovalKey: approvalKey,
		ControlLeaseTTL: 6 * time.Second, ClockSkew: 1 * time.Second,
		DelegationTTL: 24 * time.Hour, ApprovalTTL: 30 * time.Minute,
		MaxSteps: 12, MaxTokensPerStep: 4096, MaxCostMicrocredits: 50000, ContextWindow: 131072,
		DefinitionID: "platform.agent", DefinitionVersion: 1, Now: time.Now,
	}
	workerCfgB := workerCfgA
	workerCfgB.NodeBaseURL = fmt.Sprintf("http://127.0.0.1:%d", nodePortB)
	if _, err := assembly.AttachAgentWorker(graphA, depsA, workerCfgA); err != nil {
		t.Fatalf("AttachAgentWorker A: %v", err)
	}
	if _, err := assembly.AttachAgentWorker(graphB, depsB, workerCfgB); err != nil {
		t.Fatalf("AttachAgentWorker B: %v", err)
	}
	serverA := httptest.NewServer(graphA.Routes)
	t.Cleanup(serverA.Close)
	serverB := httptest.NewServer(graphB.Routes)
	t.Cleanup(serverB.Close)
	proxyA := newFaultProxy(serverA.URL)
	t.Cleanup(proxyA.server.Close)
	proxyB := newFaultProxy(serverB.URL)
	t.Cleanup(proxyB.server.Close)

	nodeBin := strings.TrimSpace(os.Getenv("BASHART_AGENT_NODE_BIN"))
	if nodeBin == "" {
		nodeBin = "node"
	}
	nodePath, err := exec.LookPath(nodeBin)
	if err != nil {
		t.Fatalf("V2 requires Node 22 on PATH: %v", err)
	}
	script := v1WorkerScript(t)
	cli := filepath.Join(filepath.Dir(script), "store", "cli.js")
	probe := filepath.Join(filepath.Dir(script), "..", "..", "scripts", "stale-guard-probe.mjs")
	if _, err := os.Stat(probe); err != nil {
		t.Fatalf("missing stale-guard probe %s: %v", probe, err)
	}
	migrate := exec.Command(nodePath, cli, "up")
	migrate.Env = append(nodeCleanEnv(),
		"BASHART_AGENT_MIGRATION_DB_URL="+dsn,
		"BASHART_AGENT_MIGRATION_SCHEMA="+agentSchema,
	)
	if out, err := migrate.CombinedOutput(); err != nil {
		t.Fatalf("migrate Agent PG schema: %v\n%s", err, out)
	}

	workRootA := filepath.Join(t.TempDir(), "worker-a")
	workRootB := filepath.Join(t.TempDir(), "worker-b")
	if err := os.MkdirAll(workRootA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workRootB, 0o700); err != nil {
		t.Fatal(err)
	}
	startNode := func(name, workerID, platformURL, workRoot string, port int) *v2Node {
		cmd := exec.Command(nodePath, script)
		cmd.Env = v2NodeEnv(dsn, agentSchema, workRoot, platformURL, port, workerID, platformToken, delegationKey, approvalKey)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatalf("start Node %s: %v", name, err)
		}
		n := &v2Node{name: name, workerID: workerID, port: port, cmd: cmd, done: make(chan error, 1)}
		go func() { n.done <- cmd.Wait() }()
		t.Cleanup(func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			select {
			case <-n.done:
			case <-time.After(5 * time.Second):
			}
		})
		return n
	}
	nodeA := startNode("a", "node-worker-a", proxyA.server.URL, workRootA, nodePortA)
	nodeB := startNode("b", "node-worker-b", proxyB.server.URL, workRootB, nodePortB)
	waitTCP(t, fmt.Sprintf("127.0.0.1:%d", nodePortA), 15*time.Second)
	waitTCP(t, fmt.Sprintf("127.0.0.1:%d", nodePortB), 15*time.Second)
	client := &http.Client{Timeout: 20 * time.Second}

	accountBefore, err := graphA.Slice1.Billing.Account(ctx, userID)
	if err != nil {
		t.Fatalf("account before: %v", err)
	}
	beforeAvailable := accountBefore.AvailableMicrocredits.Int64()

	status, raw := v1JSON(t, client, http.MethodPost, serverA.URL+"/agent/conversations/messages", user.Token, map[string]any{
		"scope":           map[string]string{"type": "asset", "id": asset.ID},
		"idempotency_key": "worker-v2-send-1", "text": "请调用受控工具并给出结论。",
		"budget_microcredits": 50000, "queue_mode": "queue",
	})
	if status != http.StatusOK {
		t.Fatalf("first send = %d %s", status, raw)
	}
	var sent struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil || sent.SessionID == "" || sent.MessageID == "" {
		t.Fatalf("send body = %s err=%v", raw, err)
	}
	var runID, approvalID string
	deadline := time.Now().Add(20 * time.Second)
	for approvalID == "" && time.Now().Before(deadline) {
		if code, pageRaw := v1JSON(t, client, http.MethodGet, serverA.URL+"/agent/sessions/"+sent.SessionID+"/runs", user.Token, nil); code == http.StatusOK {
			var page struct {
				Runs []struct {
					ID string `json:"id"`
				} `json:"runs"`
			}
			if json.Unmarshal(pageRaw, &page) == nil && len(page.Runs) > 0 {
				runID = page.Runs[0].ID
				if code, body := v1JSON(t, client, http.MethodGet, serverA.URL+"/agent/runs/"+runID, user.Token, nil); code == http.StatusOK {
					var view struct {
						Run struct {
							Status string `json:"status"`
						} `json:"run"`
						Approvals []struct {
							ID       string `json:"id"`
							ToolName string `json:"tool_name"`
							Status   string `json:"status"`
						} `json:"approvals"`
					}
					if json.Unmarshal(body, &view) == nil {
						for _, approval := range view.Approvals {
							if approval.ToolName == "critique.review.cancel" && approval.Status == "pending" {
								approvalID = approval.ID
							}
						}
					}
				}
			}
		}
		if approvalID == "" {
			time.Sleep(30 * time.Millisecond)
		}
	}
	if runID == "" || approvalID == "" {
		t.Fatalf("V2 run/approval not reached: run=%q approval=%q upstream=%d", runID, approvalID, upstreamCalls.Load())
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls before approval = %d, want 1", upstreamCalls.Load())
	}
	if !v2ControlInflight(t, serverA.URL, platformToken, userID, runID) {
		t.Fatal("E3 control/inflight = false while the control Task is active")
	}
	// Partial SSE consumption then deliberate disconnect (stream interruption).
	partialSSE, lastSSEID := readSSEPartial(t, serverA.URL, user.Token, runID, "event: tool_call", 10*time.Second)
	if !strings.Contains(partialSSE, "event: snapshot") || !strings.Contains(partialSSE, "event: tool_call") {
		t.Fatalf("partial SSE missing snapshot/tool_call: %s", partialSSE)
	}

	type runControl struct {
		workerID     string
		epoch, fence int64
	}
	readRunControl := func() (runControl, error) {
		var c runControl
		err := dbA.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT control_worker_id, control_epoch, control_fence FROM %s.agent_runs WHERE id=$1`, agentSchema), runID).
			Scan(&c.workerID, &c.epoch, &c.fence)
		return c, err
	}
	var beforeControl runControl
	deadline = time.Now().Add(5 * time.Second)
	for beforeControl.workerID == "" && time.Now().Before(deadline) {
		c, queryErr := readRunControl()
		if queryErr == nil {
			beforeControl = c
		}
		if beforeControl.workerID == "" {
			time.Sleep(30 * time.Millisecond)
		}
	}
	if beforeControl.workerID != "node-worker-a" && beforeControl.workerID != "node-worker-b" {
		t.Fatalf("unexpected control worker %q", beforeControl.workerID)
	}

	// Kill the holder before approval; survivor must wait for fenced takeover.
	var survivor *v2Node
	var survivorProxy *faultProxy
	var survivorURL, survivorID string
	if beforeControl.workerID == "node-worker-a" {
		nodeA.kill(t)
		survivor, survivorProxy, survivorURL, survivorID = nodeB, proxyB, serverB.URL, "node-worker-b"
	} else {
		nodeB.kill(t)
		survivor, survivorProxy, survivorURL, survivorID = nodeA, proxyA, serverA.URL, "node-worker-a"
	}
	_ = survivor
	var afterControl runControl
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		c, queryErr := readRunControl()
		if queryErr == nil && c.workerID == survivorID && c.epoch > beforeControl.epoch {
			afterControl = c
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if afterControl.workerID != survivorID || afterControl.epoch <= beforeControl.epoch {
		t.Fatalf("survivor %s did not take over fenced run: before=%+v after=%+v", survivorID, beforeControl, afterControl)
	}
	// Old-generation Node write is fenced by the Agent store: even if the old
	// process had survived past the Go claim, its guarded append is rejected
	// lease_lost and leaves zero rows.
	staleEventID := fmt.Sprintf("stale-probe-%s-%d-%d", beforeControl.workerID, beforeControl.fence, beforeControl.epoch)
	v2RunStaleProbe(t, nodePath, probe, dsn, agentSchema, beforeControl.workerID, beforeControl.fence, beforeControl.epoch, userID, runID)
	var staleRows int
	if err := dbA.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM %s.agent_run_events WHERE run_id=$1 AND event_id=$2`, agentSchema), runID, staleEventID).
		Scan(&staleRows); err != nil || staleRows != 0 {
		t.Fatalf("stale generation wrote event rows=%d err=%v, want zero", staleRows, err)
	}
	// Give the recovered worker a moment; it must wait on the existing pending
	// approval rather than re-running the first model step.
	time.Sleep(700 * time.Millisecond)
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("upstream calls after takeover before approval = %d, want 1 (no duplicate model step)", got)
	}

	// Arm the receipt-gap fault on the survivor's platform path, then approve.
	survivorProxy.arm(survivorID)
	decisionBody := map[string]string{"decision": "approve", "idempotency_key": "worker-v2-approval-1"}
	if code, body := v1JSON(t, client, http.MethodPost, survivorURL+"/agent/approvals/"+approvalID+"/decide", user.Token, decisionBody); code != http.StatusOK {
		t.Fatalf("approve via survivor = %d %s", code, body)
	}
	if code, body := v1JSON(t, client, http.MethodPost, survivorURL+"/agent/approvals/"+approvalID+"/decide", user.Token, decisionBody); code != http.StatusOK {
		t.Fatalf("approve replay via survivor = %d %s", code, body)
	}
	var finalStatus string
	var finalBody []byte
	deadline = time.Now().Add(40 * time.Second)
	for {
		code, body := v1JSON(t, client, http.MethodGet, survivorURL+"/agent/runs/"+runID, user.Token, nil)
		if code == http.StatusOK {
			var view struct {
				Run struct {
					Status string `json:"status"`
				} `json:"run"`
			}
			if json.Unmarshal(body, &view) == nil {
				finalStatus = view.Run.Status
			}
		}
		finalBody = body
		if finalStatus == "succeeded" || finalStatus == "failed" || finalStatus == "canceled" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("V2 run did not reach terminal: status=%q body=%s upstream=%d", finalStatus, body, upstreamCalls.Load())
		}
		time.Sleep(60 * time.Millisecond)
	}
	if finalStatus != "succeeded" {
		t.Fatalf("V2 run status=%q body=%s upstream=%d", finalStatus, finalBody, upstreamCalls.Load())
	}
	if upstreamCalls.Load() != 2 || badUpstream.Load() != 0 || !sawToolResult.Load() {
		t.Fatalf("V2 model facts calls=%d bad=%d sawToolResult=%v", upstreamCalls.Load(), badUpstream.Load(), sawToolResult.Load())
	}
	if !survivorProxy.fired.Load() {
		t.Fatal("receipt-gap fault was not injected on the surviving worker's tools/invoke")
	}
	var reviewStatus string
	if err := dbA.QueryRowContext(ctx, `SELECT status FROM critique_review_jobs WHERE id=$1`, reviewID).Scan(&reviewStatus); err != nil || reviewStatus != "canceled" {
		t.Fatalf("review status=%q err=%v, want canceled", reviewStatus, err)
	}

	// Reconnect to SSE with Last-Event-ID: strict seq > cursor, no duplicate,
	// terminal last, and full stream reaches terminal.
	resumedBody, _ := func() (string, string) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, survivorURL+"/agent/runs/"+runID+"/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+user.Token)
		if lastSSEID != "" {
			req.Header.Set("Last-Event-ID", lastSSEID)
		} else {
			req.URL.RawQuery = "after=0"
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("resume SSE: %v", err)
		}
		defer resp.Body.Close()
		body, readErr := io.ReadAll(resp.Body)
		if readErr != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("resume SSE status=%d err=%v", resp.StatusCode, readErr)
		}
		return string(body), ""
	}()
	if !strings.Contains(resumedBody, "event: snapshot") || !strings.Contains(resumedBody, "event: terminal") {
		t.Fatalf("resumed SSE missing snapshot/terminal: %s", resumedBody)
	}
	resumedIDs, lastEvent := parseSSEIDs(resumedBody)
	if lastEvent != "terminal" {
		t.Fatalf("resumed SSE last event=%q body=%s", lastEvent, resumedBody)
	}
	var resumeCursor int64
	if lastSSEID != "" {
		resumeCursor, _ = strconv.ParseInt(lastSSEID, 10, 64)
	}
	for i, id := range resumedIDs {
		if id <= resumeCursor {
			t.Fatalf("resumed SSE replayed id %d <= cursor %d; ids=%v", id, resumeCursor, resumedIDs)
		}
		if i > 0 && id <= resumedIDs[i-1] {
			t.Fatalf("resumed SSE ids not strictly ascending: %v", resumedIDs)
		}
	}
	for _, hidden := range []string{"control_task", "tool_batch", "checkpoint", "control_lease_release"} {
		if strings.Contains(resumedBody, hidden) {
			t.Fatalf("resumed SSE leaked internal %q", hidden)
		}
	}

	// Accounting and Agent PG evidence.
	rows, err := dbA.QueryContext(ctx, `SELECT id, type, status, billing_order_id, input_json FROM tasks WHERE user_id=$1 AND business_ref=$2 ORDER BY created_at, id`, userID, runID)
	if err != nil {
		t.Fatalf("list V2 tasks: %v", err)
	}
	type taskFact struct{ id, kind, status, orderID, inputJSON string }
	var tasks []taskFact
	for rows.Next() {
		var f taskFact
		if err := rows.Scan(&f.id, &f.kind, &f.status, &f.orderID, &f.inputJSON); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		tasks = append(tasks, f)
	}
	rows.Close()
	var controlTasks, modelTasks int
	var totalActual int64
	for _, task := range tasks {
		switch task.kind {
		case "agent_run":
			controlTasks++
			if task.status != "succeeded" {
				t.Fatalf("control task not succeeded: %+v", task)
			}
		case "agent_model_step":
			modelTasks++
			var status string
			var reserved, actual, refunded int64
			if err := dbA.QueryRowContext(ctx, `SELECT status, reserved_microcredits, actual_microcredits, refunded_microcredits FROM billing_orders WHERE id=$1`, task.orderID).Scan(&status, &reserved, &actual, &refunded); err != nil {
				t.Fatalf("V2 billing order: %v", err)
			}
			if task.status != "succeeded" || status != "settled" || actual <= 0 || reserved < actual || refunded != reserved-actual {
				t.Fatalf("V2 model task/order incomplete: %+v order=%s/%d/%d/%d", task, status, reserved, actual, refunded)
			}
			var settles int
			if err := dbA.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id=$1 AND entry_type='order_settle'`, task.orderID).Scan(&settles); err != nil || settles != 1 {
				t.Fatalf("V2 settle entries=%d err=%v", settles, err)
			}
			totalActual += actual
		}
	}
	if controlTasks != 1 || modelTasks != 2 {
		t.Fatalf("V2 tasks control=%d model=%d tasks=%+v", controlTasks, modelTasks, tasks)
	}
	accountAfter, err := graphA.Slice1.Billing.Account(ctx, userID)
	if err != nil {
		t.Fatalf("account after: %v", err)
	}
	if beforeAvailable-accountAfter.AvailableMicrocredits.Int64() != totalActual || accountAfter.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("V2 balance delta=%d reserved=%d want actual=%d", beforeAvailable-accountAfter.AvailableMicrocredits.Int64(), accountAfter.ReservedMicrocredits.Int64(), totalActual)
	}
	var goJournal int
	if err := dbA.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_platform_operations WHERE owner_user_id=$1 AND run_id=$2 AND status='succeeded'`, userID, runID).Scan(&goJournal); err != nil || goJournal != 1 {
		t.Fatalf("V2 Go operation journal rows=%d err=%v, want 1", goJournal, err)
	}
	for _, table := range []string{"agent_sessions", "agent_runs", "agent_run_events", "agent_approvals", "agent_receipts"} {
		var count int
		if err := dbA.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1`, table).Scan(&count); err != nil {
			t.Fatalf("check legacy Go table %s absence: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("legacy Go table %s still exists in platform DB after Plan A removal", table)
		}
	}

	var runStatus, releaseState, releaseStatus string
	var releaseAttempt, newEpoch int64
	if err := dbA.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT status, control_release_state, control_release_status, control_release_attempt, control_epoch FROM %s.agent_runs WHERE id=$1`, agentSchema), runID).
		Scan(&runStatus, &releaseState, &releaseStatus, &releaseAttempt, &newEpoch); err != nil {
		t.Fatalf("read V2 Node run: %v", err)
	}
	if runStatus != "succeeded" || releaseState != "released" || releaseStatus != "succeeded" || releaseAttempt < 1 || newEpoch <= beforeControl.epoch {
		t.Fatalf("V2 Node run facts status=%q release=%q/%q attempts=%d epoch=%d", runStatus, releaseState, releaseStatus, releaseAttempt, newEpoch)
	}
	var approved, credential, consumed, receipts int
	if err := dbA.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN credential<>'' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN consumed_at IS NOT NULL AND consumed_at<>'' THEN 1 ELSE 0 END),0) FROM %s.agent_approvals WHERE run_id=$1 AND tool_name='critique.review.cancel' AND status='approved'`, agentSchema), runID).
		Scan(&approved, &credential, &consumed); err != nil {
		t.Fatalf("read V2 Node approvals: %v", err)
	}
	if err := dbA.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM %s.agent_receipts WHERE run_id=$1 AND tool_name='critique.review.cancel' AND status='succeeded'`, agentSchema), runID).
		Scan(&receipts); err != nil {
		t.Fatalf("read V2 Node receipts: %v", err)
	}
	if approved != 1 || credential != 1 || consumed != 1 || receipts != 1 {
		t.Fatalf("V2 Node approval/credential/consumed/receipts = %d/%d/%d/%d want 1/1/1/1", approved, credential, consumed, receipts)
	}
	eventRows, err := dbA.QueryContext(ctx,
		fmt.Sprintf(`SELECT seq, kind FROM %s.agent_run_events WHERE run_id=$1 ORDER BY seq`, agentSchema), runID)
	if err != nil {
		t.Fatalf("read V2 Node events: %v", err)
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
	eventRows.Close()
	if len(seqs) < 3 || kinds[len(kinds)-1] != "terminal" {
		t.Fatalf("V2 Node events unordered/absent terminal: seqs=%v kinds=%v", seqs, kinds)
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] <= seqs[i-1] {
			t.Fatalf("V2 Node sequences not ascending: %v", seqs)
		}
	}
	terminalCount := 0
	for _, kind := range kinds {
		if kind == "terminal" {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("V2 terminal count=%d kinds=%v", terminalCount, kinds)
	}
	deadline = time.Now().Add(5 * time.Second)
	for v2ControlInflight(t, serverA.URL, platformToken, userID, runID) {
		if time.Now().After(deadline) {
			t.Fatal("E3 control/inflight stayed true after terminal/release")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// In-flight revocation: a second Run reaches pending approval for a second
	// real Critique target. Suspending the owner and then attempting approval
	// must not execute the tool or start the next model step; the unresolved
	// evidence must remain inspectable.
	reviewID2 := "worker-v2-revoke-target"
	reviewValue.Store(reviewID2)
	now2 := nowFn()
	if _, err := dbA.ExecContext(ctx, `INSERT INTO critique_review_jobs
 (id, owner_user_id, scope_type, scope_id, source_object_id, source_version, source_kind, input_fingerprint,
  rubric_version, intent_json, max_charge_microcredits, request_key, request_hash, status, revision,
  report_id, error_code, created_at, updated_at, finished_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		reviewID2, userID, "asset", asset.ID, asset.ID, fmt.Sprintf("%d", version.Version), "image",
		"v2-revoke-fingerprint", "v2-revoke-rubric", "{}", int64(0), "", "", "pending", int64(1), "", "",
		now2.Format(time.RFC3339Nano), now2.Format(time.RFC3339Nano), ""); err != nil {
		t.Fatalf("seed second pending critique review: %v", err)
	}
	secondStatus, secondRaw := v1JSON(t, client, http.MethodPost, survivorURL+"/agent/conversations/messages", user.Token, map[string]any{
		"scope":           map[string]string{"type": "asset", "id": asset.ID},
		"idempotency_key": "worker-v2-send-2", "text": "第二次：请调用受控工具。",
		"budget_microcredits": 50000, "queue_mode": "queue",
	})
	if secondStatus != http.StatusOK {
		t.Fatalf("second send = %d %s", secondStatus, secondRaw)
	}
	var sent2 struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(secondRaw, &sent2); err != nil || sent2.SessionID == "" || sent2.MessageID == "" {
		t.Fatalf("second send body=%s err=%v", secondRaw, err)
	}
	var runID2, approval2 string
	deadline = time.Now().Add(20 * time.Second)
	for deadline2 := deadline; (approval2 == "" || upstreamCalls.Load() < 3) && time.Now().Before(deadline2); {
		_ = dbA.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT id FROM %s.agent_runs WHERE session_id=$1 ORDER BY created_at DESC LIMIT 1`, agentSchema), sent2.SessionID).
			Scan(&runID2)
		if runID2 != "" {
			_ = dbA.QueryRowContext(ctx,
				fmt.Sprintf(`SELECT id FROM %s.agent_approvals WHERE run_id=$1 AND status='pending' AND tool_name='critique.review.cancel' ORDER BY requested_at DESC LIMIT 1`, agentSchema), runID2).
				Scan(&approval2)
		}
		if approval2 == "" || upstreamCalls.Load() < 3 {
			time.Sleep(30 * time.Millisecond)
		}
	}
	if runID2 == "" || approval2 == "" || upstreamCalls.Load() != 3 {
		t.Fatalf("second run pending approval not reached: run=%q approval=%q upstream=%d", runID2, approval2, upstreamCalls.Load())
	}

	// Suspended owner: a new send is refused and writes no Agent session or
	// message; an already-pending approval cannot produce a business effect.
	if _, err := dbA.ExecContext(ctx, `UPDATE users SET status='suspended' WHERE id=$1`, userID); err != nil {
		t.Fatalf("suspend owner: %v", err)
	}
	var sessionsBefore, messagesBefore int
	if err := dbA.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s.agent_sessions", agentSchema)).Scan(&sessionsBefore); err != nil {
		t.Fatal(err)
	}
	if err := dbA.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s.agent_messages", agentSchema)).Scan(&messagesBefore); err != nil {
		t.Fatal(err)
	}
	suspendedStatus, suspendedBody := v1JSON(t, client, http.MethodPost, survivorURL+"/agent/conversations/messages", user.Token, map[string]any{
		"scope":           map[string]string{"type": "asset", "id": asset.ID},
		"idempotency_key": "worker-v2-send-suspended", "text": "must not be accepted",
	})
	if suspendedStatus < 400 || suspendedStatus >= 500 {
		t.Fatalf("suspended send status=%d body=%s, want 4xx refusal", suspendedStatus, suspendedBody)
	}
	time.Sleep(300 * time.Millisecond)
	var sessionsAfter, messagesAfter int
	if err := dbA.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s.agent_sessions", agentSchema)).Scan(&sessionsAfter); err != nil {
		t.Fatal(err)
	}
	if err := dbA.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s.agent_messages", agentSchema)).Scan(&messagesAfter); err != nil {
		t.Fatal(err)
	}
	if sessionsAfter != sessionsBefore || messagesAfter != messagesBefore || upstreamCalls.Load() != 3 {
		t.Fatalf("suspended owner wrote state: sessions %d->%d messages %d->%d upstream=%d", sessionsBefore, sessionsAfter, messagesBefore, messagesAfter, upstreamCalls.Load())
	}
	revokeApproveStatus, revokeApproveBody := v1JSON(t, client, http.MethodPost,
		survivorURL+"/agent/approvals/"+approval2+"/decide", user.Token,
		map[string]string{"decision": "approve", "idempotency_key": "worker-v2-approval-2"})
	if revokeApproveStatus != http.StatusOK && (revokeApproveStatus < 400 || revokeApproveStatus >= 500) {
		t.Fatalf("revoked approval attempt = %d %s, want 200 or classified 4xx", revokeApproveStatus, revokeApproveBody)
	}
	time.Sleep(1500 * time.Millisecond)
	var review2Status string
	if err := dbA.QueryRowContext(ctx, `SELECT status FROM critique_review_jobs WHERE id=$1`, reviewID2).Scan(&review2Status); err != nil || review2Status != "pending" {
		t.Fatalf("revoked in-flight tool side effect: review2 status=%q err=%v, want pending", review2Status, err)
	}
	var goJournal2, nodeReceipts2 int
	if err := dbA.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM agent_platform_operations WHERE owner_user_id=$1 AND run_id=$2 AND status='succeeded'`, userID, runID2).
		Scan(&goJournal2); err != nil || goJournal2 != 0 {
		t.Fatalf("revoked run Go journal rows=%d err=%v, want 0", goJournal2, err)
	}
	if err := dbA.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM %s.agent_receipts WHERE run_id=$1 AND status='succeeded'`, agentSchema), runID2).
		Scan(&nodeReceipts2); err != nil || nodeReceipts2 != 0 {
		t.Fatalf("revoked run Node succeeded receipts=%d err=%v, want 0", nodeReceipts2, err)
	}
	if upstreamCalls.Load() != 3 {
		t.Fatalf("revoked run started another model step: upstream=%d, want 3", upstreamCalls.Load())
	}

	t.Logf("R02b V2 evidence: schema=%s holder=%s->%s epoch=%d->%d fence=%d->%d approval=%s faultInjected=%v staleRows=%d inflightBefore=true inflightAfter=false resumedIDs=%v lastEvent=%s calls=%d balanceDelta=%d events=%v revokeApproveStatus=%d revokeRun=%s review2=%s goJournal2=%d nodeReceipts2=%d",
		agentSchema, beforeControl.workerID, afterControl.workerID, beforeControl.epoch, afterControl.epoch,
		beforeControl.fence, afterControl.fence, approvalID, survivorProxy.fired.Load(), staleRows, resumedIDs, lastEvent,
		upstreamCalls.Load(), totalActual, kinds, revokeApproveStatus, runID2, review2Status, goJournal2, nodeReceipts2)
}
