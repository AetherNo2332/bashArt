//go:build v1_live

package assembly_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// TestAgentV1ApprovedToolContinuation is the real cross-process acceptance of
// the M1 agent execution and management chain: real Go HTTP, a real Pi Worker
// child process, a controlled external model supplier, a real Critique write
// tool behind an explicit approval, durable receipts, settlement and SSE close.
//
// It is built only under -tags v1_live because it needs the built TS worker
// (`agent/dist/src/server.js`) and Node 22 on PATH. Only the external supplier
// response and the initial Critique job row are controlled fixtures.
func TestAgentV1ApprovedToolContinuation(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := context.Background()
	// The graph test harness normally freezes its clock. The Pi child process
	// checks lease expiry against real Date.now(), so align a little ahead of
	// wall time to give the real worker a valid lease for this short test.
	g.clock.Set(time.Now().UTC().Add(5 * time.Minute))

	reviewID := "v1-review-target"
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
				if message["tool_call_id"] != "call_v1_cancel" {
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
			`{"choices":[{"message":{"content":"","tool_calls":[{"id":"call_v1_cancel","type":"function","function":{"name":"critique.review.cancel","arguments":%s}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`,
			mustJSONString(args))
	}))
	t.Cleanup(upstream.Close)

	adminID, userID := g.admin.UserID, g.user.UserID
	channel, err := g.graph.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "V1 Agent Text Upstream", BaseURL: upstream.URL, APIKey: "test-key", Enabled: true,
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

	// Seed one owned asset as the run scope and one pending Critique review as
	// the controlled write tool's real business target. No Critique worker is
	// started: the only side effect is the approved cancel through the real
	// Critique tool provider.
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

	server := httptest.NewServer(g.graph.Routes)
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 20 * time.Second}

	runCtx, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	go func() { _ = g.agent.RunDispatchLoop(runCtx, 20*time.Millisecond) }()

	script := v1WorkerScript(t)
	nodeBin := strings.TrimSpace(os.Getenv("BASHART_AGENT_NODE_BIN"))
	if nodeBin == "" {
		nodeBin = "node"
	}
	nodePath, err := exec.LookPath(nodeBin)
	if err != nil {
		t.Fatalf("V1 requires Node 22 on PATH (%s): %v", nodeBin, err)
	}
	workRoot := filepath.Join(t.TempDir(), "worker")
	if err := os.MkdirAll(workRoot, 0o700); err != nil {
		t.Fatalf("create worker root: %v", err)
	}
	node := exec.Command(nodePath, script)
	node.Env = v1WorkerEnv(server.URL, workRoot)
	node.Stdout = os.Stderr
	node.Stderr = os.Stderr
	if err := node.Start(); err != nil {
		t.Fatalf("start Pi worker: %v", err)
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
		"idempotency_key": "v1-agent-send-1", "text": "请调用受控工具，然后给出结论。",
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

	// The dispatcher creates the Run after the send. Discover it through the
	// real management read (first send deliberately returns no RunID).
	var runID string
	deadline := time.Now().Add(10 * time.Second)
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
		t.Fatal("dispatcher did not create a Run for the accepted first message")
	}

	// Open the real SSE stream before the approval decision; it must replay and
	// then stream the visible steps and close on the terminal event.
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
	deadline = time.Now().Add(20 * time.Second)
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
		t.Fatalf("no pending approval reached the management API (upstream calls=%d)", upstreamCalls.Load())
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

	// Explicit approval via the real management HTTP surface, then a same-key
	// replay that must remain idempotent.
	decisionBody := map[string]string{"decision": "approve", "idempotency_key": "v1-approval-1"}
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

	// The approved tool made exactly one real side effect through Critique.
	if err := g.db.QueryRowContext(ctx, `SELECT status FROM critique_review_jobs WHERE id=?`, reviewID).Scan(&reviewStatus); err != nil || reviewStatus != "canceled" {
		t.Fatalf("approved review cancel side effect: status=%q err=%v", reviewStatus, err)
	}
	var approvals, receipts int
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_approvals WHERE run_id=? AND tool_name='critique.review.cancel' AND status='approved'`, runID).Scan(&approvals); err != nil || approvals != 1 {
		t.Fatalf("approved rows=%d err=%v, want 1", approvals, err)
	}
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_receipts WHERE run_id=? AND tool_name='critique.review.cancel' AND status='succeeded'`, runID).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatalf("succeeded receipts=%d err=%v, want 1", receipts, err)
	}
	var operationKey string
	if err := g.db.QueryRowContext(ctx, `SELECT operation_key FROM agent_receipts WHERE run_id=? AND tool_name='critique.review.cancel'`, runID).Scan(&operationKey); err != nil || operationKey == "" {
		t.Fatalf("receipt operation key = %q err=%v", operationKey, err)
	}

	// Task/billing/event facts: two settled agent.model_step Tasks, one
	// succeeded unbilled control Task, one terminal event and one release trace.
	rows, err := g.db.QueryContext(ctx, `SELECT id, type, status, billing_order_id, operation, input_json FROM tasks WHERE user_id=? AND business_ref=? ORDER BY created_at, id`, userID, runID)
	if err != nil {
		t.Fatalf("list run tasks: %v", err)
	}
	type taskFact struct {
		id, kind, status, orderID, operation, inputJSON string
	}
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
			if err := g.db.QueryRowContext(ctx, `SELECT status, reserved_microcredits, actual_microcredits, refunded_microcredits
 FROM billing_orders WHERE id=?`, task.orderID).Scan(&status, &reserved, &actual, &refunded); err != nil {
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

	// Event order is the server-assigned monotonic sequence, with one terminal
	// state and the post-terminal release trace kept durable but out of SSE.
	eventRows, err := g.db.QueryContext(ctx, `SELECT seq, kind FROM agent_run_events WHERE run_id=? ORDER BY seq`, runID)
	if err != nil {
		t.Fatalf("list run events: %v", err)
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
		t.Fatalf("event sequence tail mismatch: seqs=%v latest=%d count=%d", seqs, final.Run.LatestSeq, final.Run.EventCount)
	}
	terminalCount := 0
	for i, kind := range kinds {
		if i > 0 && seqs[i] <= seqs[i-1] {
			t.Fatalf("event sequences not strictly ascending: %v", seqs)
		}
		if kind == "terminal" {
			terminalCount++
		}
	}
	if terminalCount != 1 || kinds[len(kinds)-1] != "control_lease_release" {
		t.Fatalf("expected one terminal followed by durable release trace: kinds=%v", kinds)
	}

	t.Logf("V1 evidence: session=%s run=%s steps=%v approval=%s operation=%s controlTask=%s modelTasks=%v modelTaskCount=%d upstreamCalls=%d balanceDelta=%d eventSeqs=%v eventKinds=%v",
		sent.SessionID, runID, stepIDs, approvalID, operationKey, controlTaskID, modelTaskIDs, modelTasks, upstreamCalls.Load(), totalActual, seqs, kinds)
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
		t.Fatalf("V1 requires the built TypeScript worker at %s (set BASHART_AGENT_NODE_SCRIPT): %v", abs, err)
	}
	return abs
}

func v1WorkerEnv(endpoint, workRoot string) []string {
	out := make([]string, 0, len(os.Environ())+8)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "BASHART_AGENT_") {
			continue
		}
		out = append(out, item)
	}
	out = append(out,
		"BASHART_AGENT_ENDPOINT="+endpoint,
		"BASHART_AGENT_TOKEN=platform-worker-token",
		"BASHART_AGENT_WORKER_ID=platform-worker-1",
		"BASHART_AGENT_POLL_MS=50",
		"BASHART_AGENT_CONCURRENCY=1",
		"BASHART_AGENT_REQUEST_TIMEOUT_MS=30000",
		"BASHART_AGENT_DRAIN_MS=1000",
		"BASHART_AGENT_WORK_ROOT="+workRoot,
	)
	return out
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
