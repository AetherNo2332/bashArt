package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/capability/agent/surface/workerhttp"
	assetsapi "bashart/backend/capability/assets/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

const (
	modelStepTestInitialCredits = int64(1_000_000)
	modelStepTestCharge         = int64(236)
	// Default upstream usage: prompt 10 (2 cached), completion 5.
	// Billing: billable input 8*10 + cached 2*3 + output 5*30 = 236.
	modelStepTestSuccessBody = `{"choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2}}}`
)

// upstreamFunc is one scripted provider response. The harness records the
// request body before invoking it so a handler can drop the connection without
// consuming the body first.
type upstreamFunc func(w http.ResponseWriter, r *http.Request, body []byte)

func modelStepConstantUpstream(response string) upstreamFunc {
	return func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}
}

type modelStepHarness struct {
	t              *testing.T
	ctx            context.Context
	db             *sql.DB
	wb             *assembly.Workbench
	runner         workerhttp.ModelStepRunner
	userID         string
	brokeID        string
	strangerID     string
	textModelCode  string
	upstream       *httptest.Server
	handler        upstreamFunc
	calls          atomic.Int64
	mu             sync.Mutex
	bodies         [][]byte
	paths          []string
	authorizations []string
}

func newModelStepHarness(t *testing.T, handler upstreamFunc) *modelStepHarness {
	t.Helper()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-model-step.db"))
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
	h := &modelStepHarness{t: t, ctx: ctx, db: db, handler: handler, textModelCode: "text-logical"}
	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, append([]byte(nil), body...))
		h.paths = append(h.paths, r.URL.Path)
		h.authorizations = append(h.authorizations, r.Header.Get("Authorization"))
		h.mu.Unlock()
		h.handler(w, r, body)
	}))
	t.Cleanup(h.upstream.Close)

	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.Provider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "agent"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "worker-agent-test",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	}
	wb, err := assembly.BuildWorkbench(deps)
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	h.wb = wb

	admin, err := wb.Slice1.Identity.Register(ctx, "agentstep", "agentstep@example.com", "correct-horse", "Agent Step")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	h.userID = admin.UserID
	broke, err := wb.Slice1.Identity.Register(ctx, "agentbroke", "agentbroke@example.com", "correct-horse", "Agent Broke")
	if err != nil {
		t.Fatalf("register broke: %v", err)
	}
	h.brokeID = broke.UserID
	stranger, err := wb.Slice1.Identity.Register(ctx, "agentstranger", "agentstranger@example.com", "correct-horse", "Agent Stranger")
	if err != nil {
		t.Fatalf("register stranger: %v", err)
	}
	h.strangerID = stranger.UserID

	if _, err := wb.Slice1.Billing.AdminGrant(ctx, h.userID, h.userID, *big.NewInt(modelStepTestInitialCredits), "agent model-step test"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	channel, err := wb.ChannelAdmin.CreateChannel(ctx, h.userID, channeladminapi.ChannelWrite{
		Name: "Agent Text Upstream", BaseURL: h.upstream.URL, APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := wb.LogicalModel.Create(ctx, h.userID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := wb.ChannelAdmin.SaveChannelModel(ctx, h.userID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-text", ProviderModelKey: "mock-text", Capability: "text",
		Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save text channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	textModel, err := wb.LogicalModel.CreateModel(ctx, h.userID, logicalmodelapi.LogicalModel{
		Code: h.textModelCode, Name: "Text Logical", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create text logical model: %v", err)
	}
	revision, err := wb.LogicalModel.PublishRevision(ctx, h.userID, textModel.ID, string(textSpec), "{}")
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := wb.LogicalModel.SavePriceSKU(ctx, h.userID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "text-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save text price sku: %v", err)
	}
	if _, err := wb.LogicalModel.SaveRoute(ctx, h.userID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}
	runner, err := assembly.NewAgentModelStepRunner(wb)
	if err != nil {
		t.Fatalf("NewAgentModelStepRunner: %v", err)
	}
	h.runner = runner
	return h
}

func (h *modelStepHarness) input(runID, stepID string, request []byte) workerhttp.ModelStepInput {
	return workerhttp.ModelStepInput{
		WorkerID: "worker-ts-1", OwnerUserID: h.userID, RunID: runID, StepID: stepID,
		StepIndex: 0, ModelID: h.textModelCode, MaxOutputTokens: 64, RequestJSON: request,
	}
}

func (h *modelStepHarness) snapshotRequests() ([][]byte, []string, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	bodies := make([][]byte, len(h.bodies))
	for i := range h.bodies {
		bodies[i] = append([]byte(nil), h.bodies[i]...)
	}
	return bodies, append([]string(nil), h.paths...), append([]string(nil), h.authorizations...)
}

func (h *modelStepHarness) count(query string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.QueryRowContext(h.ctx, query, args...).Scan(&n); err != nil {
		h.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

type modelStepTaskRow struct {
	ID                     string
	Status                 string
	ResultJSON             string
	ErrorText              string
	ProviderSucceeded      bool
	ResultPersistenceFails bool
}

func (h *modelStepHarness) task(runID string) modelStepTaskRow {
	h.t.Helper()
	var row modelStepTaskRow
	err := h.db.QueryRowContext(h.ctx, `SELECT id, status, result_json, error_text, provider_succeeded, result_persist_failed
FROM tasks WHERE user_id = ? AND business_ref = ?`, h.userID, runID).Scan(
		&row.ID, &row.Status, &row.ResultJSON, &row.ErrorText, &row.ProviderSucceeded, &row.ResultPersistenceFails)
	if err != nil {
		h.t.Fatalf("task for run %s: %v", runID, err)
	}
	return row
}

type modelStepOrderRow struct {
	ID       string
	Status   string
	Reserved int64
	Actual   int64
	Refunded int64
}

func (h *modelStepHarness) orderForTask(taskID string) modelStepOrderRow {
	h.t.Helper()
	var orderID string
	if err := h.db.QueryRowContext(h.ctx, `SELECT billing_order_id FROM tasks WHERE id = ?`, taskID).Scan(&orderID); err != nil {
		h.t.Fatalf("task %s billing order: %v", taskID, err)
	}
	var row modelStepOrderRow
	row.ID = orderID
	if err := h.db.QueryRowContext(h.ctx, `SELECT status, reserved_microcredits, actual_microcredits, refunded_microcredits
FROM billing_orders WHERE id = ?`, orderID).Scan(&row.Status, &row.Reserved, &row.Actual, &row.Refunded); err != nil {
		h.t.Fatalf("billing order %s: %v", orderID, err)
	}
	return row
}

func (h *modelStepHarness) settleRows(orderID string) int {
	h.t.Helper()
	return h.count(`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_settle'`, orderID)
}

func (h *modelStepHarness) account() (available, reserved int64) {
	h.t.Helper()
	account, err := h.wb.Slice1.Billing.Account(h.ctx, h.userID)
	if err != nil {
		h.t.Fatalf("billing account: %v", err)
	}
	return account.AvailableMicrocredits.Int64(), account.ReservedMicrocredits.Int64()
}

// assertOrderSettledOnce proves the task's billing order settled at the
// measured actual exactly once with one order_settle ledger row and a
// settle-difference refund of the unused hold. Account-wide checks stay in
// assertSettledOnce so a harness that also holds reserved funds for a failed
// step can still inspect a later settled order.
func (h *modelStepHarness) assertOrderSettledOnce(taskID string, actual int64) modelStepOrderRow {
	h.t.Helper()
	order := h.orderForTask(taskID)
	// A token quote reserves the maximum; settlement charges the measured actual
	// and writes back the difference as an order_refund settle-difference row.
	// "One charge" therefore means one order_settle row at the measured actual
	// and a refunded amount equal to reserved - actual.
	if order.Status != "settled" || order.Actual != actual || order.Refunded != order.Reserved-order.Actual {
		h.t.Fatalf("billing order = %+v, want settled at %d with refund reserved-actual", order, actual)
	}
	if rows := h.settleRows(order.ID); rows != 1 {
		h.t.Fatalf("order_settle ledger rows = %d, want 1", rows)
	}
	return order
}

// assertSettledOnce proves settlement plus a clean account: the sole settled
// charge is the measured actual with no residual hold.
func (h *modelStepHarness) assertSettledOnce(taskID string, actual int64) modelStepOrderRow {
	h.t.Helper()
	order := h.assertOrderSettledOnce(taskID, actual)
	available, reserved := h.account()
	if available != modelStepTestInitialCredits-actual || reserved != 0 {
		h.t.Fatalf("account available=%d reserved=%d, want %d/%d", available, reserved,
			modelStepTestInitialCredits-actual, 0)
	}
	return order
}

// assertFailedWithoutCharge proves a failure left no settlement row and no
// actual charge; the reserved hold is not released until Billing's refund scan.
func (h *modelStepHarness) assertFailedWithoutCharge(taskID string) modelStepOrderRow {
	h.t.Helper()
	order := h.orderForTask(taskID)
	if order.Status != "reserved" || order.Actual != 0 || order.Refunded != 0 {
		h.t.Fatalf("billing order = %+v, want reserved with zero actual/refunded", order)
	}
	if rows := h.settleRows(order.ID); rows != 0 {
		h.t.Fatalf("order_settle ledger rows = %d, want 0", rows)
	}
	available, reserved := h.account()
	if available != modelStepTestInitialCredits-order.Reserved || reserved != order.Reserved {
		h.t.Fatalf("account available=%d reserved=%d, want hold %d intact", available, reserved, order.Reserved)
	}
	return order
}

func modelStepRequest(t *testing.T, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"messages":          []any{map[string]any{"role": "user", "content": content}},
		"max_output_tokens": 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

const modelStepContentPrefix = "\u0001bashart/content/v1\u0001"

func canonicalModelStepContent(t *testing.T, parts ...map[string]any) string {
	t.Helper()
	raw := make([]any, 0, len(parts))
	for _, part := range parts {
		raw = append(raw, part)
	}
	body, err := json.Marshal(map[string]any{"parts": raw})
	if err != nil {
		t.Fatal(err)
	}
	return modelStepContentPrefix + string(body)
}

func requireModelStepFrameError(t *testing.T, err error, code string) {
	t.Helper()
	var frameErr *workerhttp.FrameError
	if !errors.As(err, &frameErr) {
		t.Fatalf("error = %T %v, want FrameError %q", err, err, code)
	}
	if frameErr.Code != code {
		t.Fatalf("frame error code = %q (%s), want %q", frameErr.Code, frameErr.Message, code)
	}
}

func TestAgentModelStepRealTaskBillingProviderPath(t *testing.T) {
	h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
	ctx := h.ctx
	request := modelStepRequest(t, "hi")
	input := h.input("run-model-step-1", "ms_step_1", request)
	out, err := h.runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep: %v", err)
	}
	if out.StepID != "ms_step_1" || out.Text != "answer" || out.StopReason != "stop" ||
		out.Usage.InputTokens != 10 || out.Usage.OutputTokens != 5 || out.Usage.CachedTokens != 2 ||
		out.CostMicrocredits != modelStepTestCharge {
		t.Fatalf("settled model-step output = %+v", out)
	}
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls after first step = %d, want 1", h.calls.Load())
	}
	bodies, paths, authorizations := h.snapshotRequests()
	if len(bodies) != 1 || paths[0] != "/v1/chat/completions" || authorizations[0] != "Bearer test-key" {
		t.Fatalf("upstream request path=%v auth=%v", paths, authorizations)
	}
	task := h.task("run-model-step-1")
	if task.Status != "succeeded" || !strings.Contains(task.ResultJSON, `"step_id":"ms_step_1"`) ||
		!strings.Contains(task.ResultJSON, `"text":"answer"`) {
		t.Fatalf("task after first step = %+v", task)
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)

	// Replay of the same run/step id and identical request returns the settled
	// Task result with no new upstream call and no new charge.
	replay, err := h.runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep replay: %v", err)
	}
	if !reflect.DeepEqual(replay, out) {
		t.Fatalf("replay output = %+v, want %+v", replay, out)
	}
	if h.calls.Load() != 1 {
		t.Fatalf("replay called upstream: calls=%d", h.calls.Load())
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)

	// Same run/step id with different input is refused by Task fingerprinting:
	// no upstream call, no second task, no second charge.
	changed := input
	changed.RequestJSON = modelStepRequest(t, "different")
	_, err = h.runner.ModelStep(ctx, changed)
	requireModelStepFrameError(t, err, "duplicate_step_mismatch")
	if h.calls.Load() != 1 {
		t.Fatalf("changed-parameter replay called upstream: calls=%d", h.calls.Load())
	}
	if n := h.count(`SELECT COUNT(*) FROM tasks WHERE user_id = ?`, h.userID); n != 1 {
		t.Fatalf("tasks after fingerprint mismatch = %d, want 1", n)
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)
}

func TestAgentModelStepInsufficientBudgetHasZeroUpstreamAndZeroCharge(t *testing.T) {
	h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
	ctx := h.ctx
	input := h.input("run-model-step-broke", "ms_step_broke", modelStepRequest(t, "hi"))
	input.OwnerUserID = h.brokeID
	_, err := h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "budget_exhausted")
	if h.calls.Load() != 0 {
		t.Fatalf("budget-exhausted request called upstream: calls=%d", h.calls.Load())
	}
	for _, table := range []string{"tasks", "billing_orders", "credit_ledger_entries"} {
		if n := h.count(`SELECT COUNT(*) FROM `+table+` WHERE user_id = ?`, h.brokeID); n != 0 {
			t.Fatalf("%s rows for broke user = %d, want 0", table, n)
		}
	}
	account, err := h.wb.Slice1.Billing.Account(ctx, h.brokeID)
	if err != nil {
		t.Fatalf("broke account: %v", err)
	}
	if account.AvailableMicrocredits.Sign() != 0 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("broke account available=%s reserved=%s, want 0/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	// Repeating the refused step still neither reserves nor calls upstream.
	_, err = h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "budget_exhausted")
	if h.calls.Load() != 0 {
		t.Fatalf("repeated budget-exhausted request called upstream: calls=%d", h.calls.Load())
	}
	if n := h.count(`SELECT COUNT(*) FROM billing_orders WHERE user_id = ?`, h.brokeID); n != 0 {
		t.Fatalf("billing orders after repeated refusal = %d, want 0", n)
	}
}

func TestAgentModelStepAuthorizedImageAssetDeliveredToProvider(t *testing.T) {
	h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
	ctx := h.ctx
	if _, err := h.wb.Slice1.Policy.Set(ctx, h.userID, "storage.system", json.RawMessage(
		`{"bucket":"agent","endpoint":"https://oss.example.test","cdn_base_url":"https://cdn.example.test"}`), 0); err != nil {
		t.Fatalf("configure storage.system: %v", err)
	}
	assetID := h.createImageAssetWithTwoVersions()
	content := canonicalModelStepContent(t,
		map[string]any{"type": "text", "text": "look"},
		map[string]any{"type": "asset", "ref": assetID, "version": "v1", "kind": "image", "mime_type": "image/png", "alt": "pic"},
		map[string]any{"type": "text", "text": "then"},
	)
	input := h.input("run-asset-1", "ms_asset_1", modelStepRequest(t, content))
	out, err := h.runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep asset step: %v", err)
	}
	if out.Text != "answer" || out.CostMicrocredits != modelStepTestCharge {
		t.Fatalf("asset step output = %+v", out)
	}
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", h.calls.Load())
	}
	bodies, paths, authorizations := h.snapshotRequests()
	if paths[0] != "/v1/chat/completions" || authorizations[0] != "Bearer test-key" {
		t.Fatalf("upstream path=%v auth=%v", paths, authorizations)
	}
	var body map[string]any
	if err := json.Unmarshal(bodies[0], &body); err != nil {
		t.Fatalf("upstream body is not JSON: %v", err)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("upstream messages = %#v", body["messages"])
	}
	message, _ := messages[0].(map[string]any)
	blocks, _ := message["content"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("user content blocks = %#v, want 3 ordered blocks", message["content"])
	}
	first, _ := blocks[0].(map[string]any)
	image, _ := blocks[1].(map[string]any)
	last, _ := blocks[2].(map[string]any)
	if first["type"] != "text" || first["text"] != "look" || last["type"] != "text" || last["text"] != "then" {
		t.Fatalf("text blocks out of order: %#v / %#v", first, last)
	}
	imageURL, _ := image["image_url"].(map[string]any)
	url, _ := imageURL["url"].(string)
	if image["type"] != "image_url" || !strings.HasPrefix(url, "https://cdn.example.test/agent/asset-v1.png?d=") {
		t.Fatalf("image block = %#v, want signed v1 image_url", image)
	}
	if strings.Contains(url, "asset-v2.png") || strings.Contains(string(bodies[0]), "asset-v2.png") {
		t.Fatalf("request substituted another asset version: %#v", image)
	}
	// The pinned request carried no URL: only the provider transport fields
	// (image_url) contain the signed URL, never a prompt text block.
	for _, raw := range blocks {
		block, _ := raw.(map[string]any)
		if text, ok := block["text"].(string); ok && (strings.Contains(text, "cdn.example.test") || strings.Contains(text, "?d=")) {
			t.Fatalf("asset URL leaked into prompt text: %#v", block)
		}
	}
	if strings.Contains(string(bodies[0]), "test-key") || strings.Contains(url, "test-key") {
		t.Fatalf("provider credential leaked into request body")
	}
	task := h.task("run-asset-1")
	if task.Status != "succeeded" {
		t.Fatalf("asset task = %+v", task)
	}
	if strings.Contains(task.ResultJSON, "cdn.example.test") || strings.Contains(task.ResultJSON, "?d=") {
		t.Fatalf("task result persisted the signed asset URL")
	}
	var frozen struct {
		Request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		} `json:"request"`
	}
	if err := json.Unmarshal([]byte(h.countString(`SELECT input_json FROM tasks WHERE id = ?`, task.ID)), &frozen); err != nil {
		t.Fatalf("decode frozen task input: %v", err)
	}
	if len(frozen.Request.Messages) != 1 || !strings.Contains(frozen.Request.Messages[0].Content, `"ref":"`+assetID+`"`) {
		t.Fatalf("frozen request lost the pinned asset reference: %+v", frozen.Request.Messages)
	}
	if strings.Contains(h.countString(`SELECT input_json FROM tasks WHERE id = ?`, task.ID), "cdn.example.test") ||
		strings.Contains(h.countString(`SELECT input_json FROM tasks WHERE id = ?`, task.ID), "?d=") {
		t.Fatalf("frozen task input persisted the signed asset URL")
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)
}

func TestAgentModelStepAuthorizedAssetDenialsDispatchNothing(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *modelStepHarness) (assetRef, version, kind, ownerArg string)
	}{
		{
			name: "foreign owner asset is denied",
			setup: func(t *testing.T, h *modelStepHarness) (string, string, string, string) {
				asset, err := h.wb.Slice1.Assets.Create(h.ctx, h.strangerID, "", "Foreign Pic", "image")
				if err != nil {
					t.Fatalf("create foreign asset: %v", err)
				}
				// Distinct UploadKey/object key so a leaked URL would be visible
				// in the upstream body.
				foreignBytes := miniPNG(t)
				resource, err := h.wb.Slice1.Assets.PutBytes(h.ctx, assetsapi.UploadRequest{
					UserID: h.strangerID, UploadKey: "agent-foreign-v1", TotalSize: int64(len(foreignBytes)),
					Kind: "image", ObjectKey: "agent/foreign-v1.png",
				}, foreignBytes)
				if err != nil {
					t.Fatalf("foreign resource: %v", err)
				}
				if _, err := h.wb.Slice1.Assets.AddVersion(h.ctx, h.strangerID, asset.ID, resource.ID); err != nil {
					t.Fatalf("foreign version: %v", err)
				}
				return asset.ID, "1", "image", h.strangerID
			},
		},
		{
			name: "unpinned future version is denied",
			setup: func(t *testing.T, h *modelStepHarness) (string, string, string, string) {
				return h.createImageAssetWithTwoVersions(), "9", "image", ""
			},
		},
		{
			name: "catalog kind mismatch is denied",
			setup: func(t *testing.T, h *modelStepHarness) (string, string, string, string) {
				fileBytes := []byte("not-an-image")
				resource, err := h.wb.Slice1.Assets.PutBytes(h.ctx, assetsapi.UploadRequest{
					UserID: h.userID, UploadKey: "agent-file-v1", TotalSize: int64(len(fileBytes)),
					Kind: "file", ObjectKey: "agent/file-v1.bin",
				}, fileBytes)
				if err != nil {
					t.Fatalf("file resource: %v", err)
				}
				fileAsset, err := h.wb.Slice1.Assets.Create(h.ctx, h.userID, "", "Caller File", "file")
				if err != nil {
					t.Fatalf("file asset: %v", err)
				}
				if _, err := h.wb.Slice1.Assets.AddVersion(h.ctx, h.userID, fileAsset.ID, resource.ID); err != nil {
					t.Fatalf("file version: %v", err)
				}
				return fileAsset.ID, "1", "image", ""
			},
		},
		{
			name: "resource kind mismatch is denied",
			setup: func(t *testing.T, h *modelStepHarness) (string, string, string, string) {
				// The catalog asset claims image while the bound resource row is
				// a file: both the asset kind and the resource kind must agree
				// with the canonical part before a signed URL is released.
				fileBytes := []byte("not-an-image")
				resource, err := h.wb.Slice1.Assets.PutBytes(h.ctx, assetsapi.UploadRequest{
					UserID: h.userID, UploadKey: "agent-mismatch-v1", TotalSize: int64(len(fileBytes)),
					Kind: "file", ObjectKey: "agent/mismatch-v1.bin",
				}, fileBytes)
				if err != nil {
					t.Fatalf("mismatch resource: %v", err)
				}
				asset, err := h.wb.Slice1.Assets.Create(h.ctx, h.userID, "", "Mismatched Pic", "image")
				if err != nil {
					t.Fatalf("mismatch asset: %v", err)
				}
				if _, err := h.wb.Slice1.Assets.AddVersion(h.ctx, h.userID, asset.ID, resource.ID); err != nil {
					t.Fatalf("mismatch version: %v", err)
				}
				return asset.ID, "1", "image", ""
			},
		},
		{
			name: "protocol cannot carry video asset kind",
			setup: func(t *testing.T, h *modelStepHarness) (string, string, string, string) {
				return h.createImageAssetWithTwoVersions(), "1", "video", ""
			},
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
			ctx := h.ctx
			if _, err := h.wb.Slice1.Policy.Set(ctx, h.userID, "storage.system", json.RawMessage(
				`{"bucket":"agent","endpoint":"https://oss.example.test","cdn_base_url":"https://cdn.example.test"}`), 0); err != nil {
				t.Fatalf("configure storage.system: %v", err)
			}
			assetRef, version, kind, ownerArg := tc.setup(t, h)
			runID := fmt.Sprintf("run-asset-denied-%d", i)
			stepID := fmt.Sprintf("ms_asset_denied_%d", i)
			content := canonicalModelStepContent(t,
				map[string]any{"type": "text", "text": "look"},
				map[string]any{"type": "asset", "ref": assetRef, "version": version, "kind": kind},
			)
			body, err := json.Marshal(map[string]any{
				"messages":          []any{map[string]any{"role": "user", "content": content}},
				"max_output_tokens": 64,
				"owner_user_id":     firstNonEmpty(ownerArg, h.brokeID),
				"owner":             firstNonEmpty(ownerArg, h.brokeID),
			})
			if err != nil {
				t.Fatal(err)
			}
			callsBefore := h.calls.Load()
			_, err = h.runner.ModelStep(ctx, h.input(runID, stepID, body))
			requireModelStepFrameError(t, err, "invalid_value")
			if h.calls.Load() != callsBefore {
				t.Fatalf("denied asset request dispatched upstream: calls %d -> %d", callsBefore, h.calls.Load())
			}
			task := h.task(runID)
			if task.Status != "failed" || task.ProviderSucceeded {
				t.Fatalf("denied asset task = %+v, want plain failed", task)
			}
			h.assertFailedWithoutCharge(task.ID)
			// Retrying the same failed step neither dispatches nor charges.
			_, err = h.runner.ModelStep(ctx, h.input(runID, stepID, body))
			requireModelStepFrameError(t, err, "internal")
			if h.calls.Load() != callsBefore {
				t.Fatalf("replayed denied asset request dispatched upstream: calls=%d", h.calls.Load())
			}
			h.assertFailedWithoutCharge(task.ID)
		})
	}
}

func TestAgentModelStepUnknownOutcomeAfterDispatchFailsClosed(t *testing.T) {
	var served atomic.Int32
	h := newModelStepHarness(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		if served.Add(1) > 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(modelStepTestSuccessBody))
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("test upstream cannot hijack the connection")
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack upstream connection: %v", err)
			return
		}
		_ = conn.Close()
	})
	ctx := h.ctx
	request := modelStepRequest(t, "hi")
	input := h.input("run-model-step-abort", "ms_step_abort", request)
	_, err := h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls after aborted transport = %d, want 1", h.calls.Load())
	}
	task := h.task("run-model-step-abort")
	if task.Status != "failed" || task.ProviderSucceeded || task.ResultPersistenceFails {
		t.Fatalf("aborted transport task = %+v, want failed without provider success evidence", task)
	}
	if !strings.Contains(task.ErrorText, "outcome is unknown") {
		t.Fatalf("aborted transport task error = %q, want unknown-outcome explanation", task.ErrorText)
	}
	if task.ResultJSON != "" {
		t.Fatalf("aborted transport task has invented result: %q", task.ResultJSON)
	}
	order := h.assertFailedWithoutCharge(task.ID)
	if order.Status == "settled" || order.Status == "refunded" {
		t.Fatalf("aborted transport settled the order: %+v", order)
	}
	// Retrying the same stable step id after an unknown outcome must neither
	// call the provider again nor move money: the durable task is terminal.
	_, err = h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("unknown-outcome replay called upstream again: calls=%d", h.calls.Load())
	}
	h.assertFailedWithoutCharge(task.ID)

	// A fresh step in a different run is a new task and a new call; it is not a
	// retry of the unknown outcome and does not reuse the failed task's hold.
	_, err = h.runner.ModelStep(ctx, h.input("run-model-step-abort-next", "ms_step_abort_next", request))
	if err != nil {
		t.Fatalf("next distinct step after unknown outcome: %v", err)
	}
	if h.calls.Load() != 2 {
		t.Fatalf("distinct next step calls = %d, want 2", h.calls.Load())
	}
	next := h.task("run-model-step-abort-next")
	if next.Status != "succeeded" {
		t.Fatalf("next distinct step = %+v, want succeeded", next)
	}
	h.assertOrderSettledOnce(next.ID, modelStepTestCharge)
	// The earlier unknown-outcome task stays failed with its hold intact.
	stillFailed := h.task("run-model-step-abort")
	if stillFailed.Status != "failed" || stillFailed.ProviderSucceeded || stillFailed.ResultPersistenceFails {
		t.Fatalf("failed first step changed after next step: %+v", stillFailed)
	}
	firstOrder := h.orderForTask(task.ID)
	if firstOrder.Status != "reserved" || firstOrder.Actual != 0 || h.settleRows(firstOrder.ID) != 0 {
		t.Fatalf("failed first step billing = %+v settleRows=%d", firstOrder, h.settleRows(firstOrder.ID))
	}
}

func TestAgentModelStepReclaimedTaskAfterDispatchIsNotReexecuted(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	h := newModelStepHarness(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		enteredOnce.Do(func() { close(entered) })
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(modelStepTestSuccessBody))
	})
	ctx := h.ctx
	const runID = "run-model-step-reclaimed"
	input := h.input(runID, "ms_step_reclaimed", modelStepRequest(t, "hi"))
	firstDone := make(chan error, 1)
	go func() {
		_, err := h.runner.ModelStep(ctx, input)
		firstDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream did not receive the first dispatched request")
	}
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls at dispatch = %d, want 1", h.calls.Load())
	}
	// The first worker is still waiting for the provider response while its
	// lease expires (pause/crash model). A second claim can take over the
	// running task, whose provider outcome is now unknown: the request was
	// dispatched but no result or settlement exists.
	if _, err := h.db.ExecContext(ctx, `UPDATE tasks SET lease_expires_at = ? WHERE user_id = ? AND business_ref = ?`,
		"2000-01-01T00:00:00Z", h.userID, runID); err != nil {
		t.Fatalf("expire running model-step lease: %v", err)
	}
	secondDone := make(chan error, 1)
	go func() {
		_, err := h.runner.ModelStep(ctx, input)
		secondDone <- err
	}()
	var secondErr error
	select {
	case secondErr = <-secondDone:
	case <-time.After(10 * time.Second):
		t.Fatal("reclaimed model-step call did not finish")
	}
	requireModelStepFrameError(t, secondErr, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("reclaimed unknown-outcome task dispatched again: calls=%d", h.calls.Load())
	}
	reclaimed := h.task(runID)
	if reclaimed.Status != "failed" || reclaimed.ProviderSucceeded || reclaimed.ResultPersistenceFails ||
		reclaimed.ResultJSON != "" || !strings.Contains(reclaimed.ErrorText, "reclaimed") {
		t.Fatalf("reclaimed task = %+v, want failed unknown-outcome record without invented result", reclaimed)
	}
	h.assertFailedWithoutCharge(reclaimed.ID)

	// Release the original provider response. The superseded first worker must
	// not settle, persist a result, or overwrite the terminal failure.
	unblock()
	select {
	case firstErr := <-firstDone:
		requireModelStepFrameError(t, firstErr, "lease_lost")
	case <-time.After(5 * time.Second):
		t.Fatal("superseded first worker did not finish after upstream release")
	}
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls after releasing first worker = %d, want 1", h.calls.Load())
	}
	final := h.task(runID)
	if final.Status != "failed" || final.ResultJSON != "" || final.ProviderSucceeded || final.ResultPersistenceFails {
		t.Fatalf("final task = %+v, want unchanged failed unknown-outcome record", final)
	}
	h.assertFailedWithoutCharge(final.ID)
}

func TestAgentModelStepPersistentResultPersistenceFailureKeepsSingleCharge(t *testing.T) {
	h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
	ctx := h.ctx
	// Fail every terminal succeeded task write. Billing settlement is a separate
	// committed step before the task write, so this simulates a settled charge
	// whose terminal task persistence keeps failing.
	if _, err := h.db.ExecContext(ctx, `CREATE TRIGGER modelstep_abort_terminal BEFORE UPDATE ON tasks
WHEN NEW.status = 'succeeded' AND OLD.status = 'running'
BEGIN SELECT RAISE(ABORT, 'injected model-step terminal task write failure'); END`); err != nil {
		t.Fatalf("install terminal write trigger: %v", err)
	}
	input := h.input("run-model-step-lost", "ms_step_lost", modelStepRequest(t, "hi"))
	_, err := h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("upstream calls after persistent task write failure = %d, want 1", h.calls.Load())
	}
	task := h.task("run-model-step-lost")
	if task.Status != "failed" || !task.ProviderSucceeded || !task.ResultPersistenceFails {
		t.Fatalf("task after persistent write failure = %+v, want failed with provider success/persistence evidence", task)
	}
	if task.ResultJSON != "" {
		t.Fatalf("task after persistent write failure has result: %q", task.ResultJSON)
	}
	if !strings.Contains(task.ErrorText, "could not be persisted") {
		t.Fatalf("task error = %q, want persistence failure explanation", task.ErrorText)
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)

	// Replaying the stable step must not call the provider or charge again. The
	// result body is lost, so the replay reports a stop error rather than
	// inventing a success.
	_, err = h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("replay after lost result called upstream: calls=%d", h.calls.Load())
	}
	h.assertSettledOnce(task.ID, modelStepTestCharge)
}

func TestAgentModelStepSettledOrderWithLostTaskResultIsNotReexecuted(t *testing.T) {
	h := newModelStepHarness(t, modelStepConstantUpstream(modelStepTestSuccessBody))
	ctx := h.ctx
	input := h.input("run-model-step-reclaim", "ms_step_reclaim", modelStepRequest(t, "hi"))
	first, err := h.runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("first ModelStep: %v", err)
	}
	if first.CostMicrocredits != modelStepTestCharge || h.calls.Load() != 1 {
		t.Fatalf("first output = %+v calls=%d", first, h.calls.Load())
	}
	task := h.task("run-model-step-reclaim")
	h.assertSettledOnce(task.ID, modelStepTestCharge)

	// Simulate a process dying after Billing settled but before the terminal
	// task state became durable: the task is running again with an expired
	// lease and no result, while the billing order is already settled.
	if _, err := h.db.ExecContext(ctx, `UPDATE tasks SET status = 'running', stage = 'claimed', lease_owner = '',
 lease_expires_at = '2000-01-01T00:00:00Z', result_json = '', error_text = '', completed_at = NULL,
 provider_succeeded = FALSE, result_persist_failed = FALSE WHERE id = ?`, task.ID); err != nil {
		t.Fatalf("simulate lost task result: %v", err)
	}
	// A replay re-claims the orphaned task. It must notice the settled order and
	// fail closed with provider evidence, never call or charge the provider again.
	_, err = h.runner.ModelStep(ctx, input)
	requireModelStepFrameError(t, err, "internal")
	if h.calls.Load() != 1 {
		t.Fatalf("reclaimed settled task called upstream again: calls=%d", h.calls.Load())
	}
	reclaimed := h.task("run-model-step-reclaim")
	if reclaimed.Status != "failed" || !reclaimed.ProviderSucceeded || !reclaimed.ResultPersistenceFails {
		t.Fatalf("reclaimed settled task = %+v, want failed with provider success/persistence evidence", reclaimed)
	}
	if reclaimed.ResultJSON != "" {
		t.Fatalf("reclaimed settled task invented a result: %q", reclaimed.ResultJSON)
	}
	settledAgain := h.assertSettledOnce(reclaimed.ID, modelStepTestCharge)
	if settledAgain.Actual != modelStepTestCharge {
		t.Fatalf("reclaimed task charge = %d, want %d", settledAgain.Actual, modelStepTestCharge)
	}
}

// countString returns one TEXT column for the single matching row.
func (h *modelStepHarness) countString(query string, args ...any) string {
	h.t.Helper()
	var value string
	if err := h.db.QueryRowContext(h.ctx, query, args...).Scan(&value); err != nil {
		h.t.Fatalf("query %q: %v", query, err)
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// createImageAssetWithTwoVersions creates an owned image asset with versions 1
// and 2 pointing at distinct object keys, so a version substitution would be
// visible in the signed provider URL.
func (h *modelStepHarness) createImageAssetWithTwoVersions() string {
	h.t.Helper()
	ctx := h.ctx
	var assetID string
	for i, objectKey := range []string{"agent/asset-v1.png", "agent/asset-v2.png"} {
		imageBytes := miniPNG(h.t)
		resource, err := h.wb.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
			UserID: h.userID, UploadKey: fmt.Sprintf("agent-asset-v%d", i+1), TotalSize: int64(len(imageBytes)),
			Kind: "image", ObjectKey: objectKey,
		}, imageBytes)
		if err != nil {
			h.t.Fatalf("upload asset version %d: %v", i+1, err)
		}
		if i == 0 {
			asset, err := h.wb.Slice1.Assets.Create(ctx, h.userID, "", "Agent Pic", "image")
			if err != nil {
				h.t.Fatalf("create asset: %v", err)
			}
			assetID = asset.ID
			if _, err := h.wb.Slice1.Assets.AddVersion(ctx, h.userID, asset.ID, resource.ID); err != nil {
				h.t.Fatalf("add asset version 1: %v", err)
			}
			continue
		}
		version, err := h.wb.Slice1.Assets.AddVersion(ctx, h.userID, assetID, resource.ID)
		if err != nil {
			h.t.Fatalf("add asset version 2: %v", err)
		}
		if version.Version != 2 {
			h.t.Fatalf("second asset version = %d, want 2", version.Version)
		}
	}
	return assetID
}
