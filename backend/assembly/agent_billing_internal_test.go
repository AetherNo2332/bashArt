package assembly

// Internal focused test for the settled-then-terminal-persistence-failure retry
// path of the agent model-step runner. A transient task write failure injected
// after Billing already settled must converge on the same task/result with one
// charge: CompleteClaimed sees the already-settled order at the same actual,
// settles nothing again and writes the terminal result on the next attempt.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

	"bashart/backend/capability/agent/surface/workerhttp"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// retryKV is the minimal in-memory assembly.KV used by the retry test, with
// separate counter and string namespaces like the shared Redis adapter.
type retryKV struct {
	mu     sync.Mutex
	counts map[string]int64
	values map[string]string
}

func newRetryKV() *retryKV {
	return &retryKV{counts: map[string]int64{}, values: map[string]string{}}
}

func (k *retryKV) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.counts[key] += delta
	return k.counts[key], nil
}

func (k *retryKV) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.values[key]; ok {
		return false, nil
	}
	k.values[key] = "1"
	return true, nil
}

func (k *retryKV) Lease(_ context.Context, key string, _ time.Duration) (func() error, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.values[key]; ok {
		return nil, false, nil
	}
	k.values[key] = "lease"
	return func() error {
		k.mu.Lock()
		defer k.mu.Unlock()
		delete(k.values, key)
		return nil
	}, true, nil
}

func (k *retryKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	value, ok := k.values[key]
	return value, ok, nil
}

func (k *retryKV) Put(_ context.Context, key, value string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.values[key] = value
	return nil
}

func (k *retryKV) Delete(_ context.Context, keys ...string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		delete(k.values, key)
	}
	return nil
}

func (k *retryKV) Publish(context.Context, string, string) error { return nil }

// retryObjects is an intentionally unused object/local store stub: this test
// only exercises Task+Billing+text provider settlement and never touches media.
type retryObjects struct{}

var errRetryObjectsUnused = errors.New("retry test must not touch media objects")

func (retryObjects) Put(context.Context, string, []byte) error    { return errRetryObjectsUnused }
func (retryObjects) Delete(context.Context, string) error         { return errRetryObjectsUnused }
func (retryObjects) Join(context.Context, string, []string) error { return errRetryObjectsUnused }
func (retryObjects) FreeBytes(context.Context, string) (int64, error) {
	return 0, errRetryObjectsUnused
}
func (retryObjects) Read(context.Context, string) ([]byte, error) { return nil, errRetryObjectsUnused }
func (retryObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, errRetryObjectsUnused
}
func (retryObjects) Remove(context.Context, string) error { return errRetryObjectsUnused }

func TestAgentModelStepTransientTaskWriteFailureAfterSettlementRetriesWithOneCharge(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-model-step-retry.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	var upstreamCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2}}}`))
	}))
	t.Cleanup(upstream.Close)
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	var objects retryObjects
	wb, err := BuildWorkbench(WorkbenchDeps{
		Slice1: Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newRetryKV(),
			Assets: AssetsDeps{Objects: objects, Local: objects, SealKey: make([]byte, 32)},
			Identity: IdentityDeps{
				Providers: []identityapi.Provider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "agent"},
				GrantKeys: [][]byte{[]byte("0123456789abcdef0123456789abcdef")},
				Outbound:  outboundClient,
			},
			Billing: BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "worker-agent-retry-test",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	owner, err := wb.Slice1.Identity.Register(ctx, "retryowner", "retryowner@example.com", "correct-horse", "Retry Owner")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := wb.Slice1.Billing.AdminGrant(ctx, owner.UserID, owner.UserID, *big.NewInt(1_000_000), "retry test grant"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	channel, err := wb.ChannelAdmin.CreateChannel(ctx, owner.UserID, channeladminapi.ChannelWrite{
		Name: "Retry Text Upstream", BaseURL: upstream.URL, APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := wb.LogicalModel.Create(ctx, owner.UserID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := wb.ChannelAdmin.SaveChannelModel(ctx, owner.UserID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-text", ProviderModelKey: "mock-text", Capability: "text",
		Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	textModel, err := wb.LogicalModel.CreateModel(ctx, owner.UserID, logicalmodelapi.LogicalModel{
		Code: "text-logical", Name: "Text Logical", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create text model: %v", err)
	}
	revision, err := wb.LogicalModel.PublishRevision(ctx, owner.UserID, textModel.ID, string(textSpec), "{}")
	if err != nil {
		t.Fatalf("publish revision: %v", err)
	}
	if _, err := wb.LogicalModel.SavePriceSKU(ctx, owner.UserID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "text-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save price sku: %v", err)
	}
	if _, err := wb.LogicalModel.SaveRoute(ctx, owner.UserID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save route: %v", err)
	}

	runner, err := newAgentModelStepRunner(wb)
	if err != nil {
		t.Fatalf("newAgentModelStepRunner: %v", err)
	}
	// Fail the first terminal task UPDATE for a succeeded completion. Billing
	// settlement runs before that UPDATE and commits separately, so the first
	// CompleteClaimed leaves a settled order with no terminal task state.
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER modelstep_retry_abort_terminal BEFORE UPDATE ON tasks
WHEN NEW.status = 'succeeded' AND OLD.status = 'running'
BEGIN SELECT RAISE(ABORT, 'injected terminal task write failure'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	realComplete := runner.tasks.CompleteClaimed
	var completionAttempts atomic.Int64
	runner.completeClaimed = func(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
		attempt := completionAttempts.Add(1)
		err := realComplete(ctx, lease, completion)
		if attempt == 1 {
			// Drop the trigger after the first real CompleteClaimed failed so the
			// retry inside the same ModelStep can persist the same result.
			if _, dropErr := db.ExecContext(context.Background(), `DROP TRIGGER IF EXISTS modelstep_retry_abort_terminal`); dropErr != nil {
				if err == nil {
					return dropErr
				}
				return errors.Join(err, dropErr)
			}
		}
		return err
	}

	request := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":64}`)
	input := workerhttp.ModelStepInput{
		WorkerID: "worker-ts-1", OwnerUserID: owner.UserID, RunID: "run-model-step-retry", StepID: "ms_step_1",
		StepIndex: 0, ModelID: textModel.Code, MaxOutputTokens: 64, RequestJSON: request,
	}
	out, err := runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep after transient terminal write failure: %v", err)
	}
	if out.StepID != "ms_step_1" || out.Text != "answer" || out.StopReason != "stop" ||
		out.Usage.InputTokens != 10 || out.Usage.OutputTokens != 5 || out.Usage.CachedTokens != 2 ||
		out.CostMicrocredits != 236 {
		t.Fatalf("settled model-step output = %+v", out)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", upstreamCalls.Load())
	}
	if completionAttempts.Load() != 2 {
		t.Fatalf("CompleteClaimed attempts = %d, want 2 (first failed after settlement, second converged)", completionAttempts.Load())
	}
	var (
		taskID, taskStatus, resultJSON, orderID string
	)
	if err := db.QueryRowContext(ctx, `SELECT id, status, result_json, billing_order_id FROM tasks WHERE business_ref = ?`,
		"run-model-step-retry").Scan(&taskID, &taskStatus, &resultJSON, &orderID); err != nil {
		t.Fatalf("load task: %v", err)
	}
	if taskStatus != "succeeded" || !strings.Contains(resultJSON, `"step_id":"ms_step_1"`) ||
		!strings.Contains(resultJSON, `"text":"answer"`) {
		t.Fatalf("task status=%q result=%q, want persisted succeeded result", taskStatus, resultJSON)
	}
	var orderStatus string
	var actual int64
	if err := db.QueryRowContext(ctx, `SELECT status, actual_microcredits FROM billing_orders WHERE id = ?`, orderID).
		Scan(&orderStatus, &actual); err != nil {
		t.Fatalf("load order: %v", err)
	}
	if orderStatus != "settled" || actual != 236 {
		t.Fatalf("billing order status=%q actual=%d, want settled/236", orderStatus, actual)
	}
	settleRows := func() int {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_settle'`, orderID).Scan(&n); err != nil {
			t.Fatalf("count settle rows: %v", err)
		}
		return n
	}
	if n := settleRows(); n != 1 {
		t.Fatalf("order_settle rows = %d, want exactly 1", n)
	}
	account, err := wb.Slice1.Billing.Account(ctx, owner.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_000_000-236 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account available=%s reserved=%s, want 999764/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}

	// The stable step id replays the converged result without another call,
	// completion attempt or charge.
	replay, err := runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep replay: %v", err)
	}
	if !reflect.DeepEqual(replay, out) {
		t.Fatalf("replay output = %+v, want %+v", replay, out)
	}
	if upstreamCalls.Load() != 1 || completionAttempts.Load() != 2 || settleRows() != 1 {
		t.Fatalf("replay side effects: upstream=%d attempts=%d settleRows=%d", upstreamCalls.Load(), completionAttempts.Load(), settleRows())
	}
	replayAccount, err := wb.Slice1.Billing.Account(ctx, owner.UserID)
	if err != nil {
		t.Fatalf("account after replay: %v", err)
	}
	if replayAccount.AvailableMicrocredits.Int64() != 1_000_000-236 || replayAccount.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after replay available=%s reserved=%s", replayAccount.AvailableMicrocredits.String(), replayAccount.ReservedMicrocredits.String())
	}
}

func TestParsePinnedAssetVersion(t *testing.T) {
	valid := map[string]int32{"1": 1, "v2": 2, "V3": 3, " 12 ": 12, "v10": 10}
	for raw, want := range valid {
		got, ok := parsePinnedAssetVersion(raw)
		if !ok || got != want {
			t.Fatalf("parsePinnedAssetVersion(%q) = (%d,%v), want (%d,true)", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", " ", "v", "0", "-1", "1.0", "1e2", "v1x", "01x", "latest"} {
		if got, ok := parsePinnedAssetVersion(raw); ok {
			t.Fatalf("parsePinnedAssetVersion(%q) = (%d,true), want refusal", raw, got)
		}
	}
	for _, kind := range []string{"image", "video", "audio", "file"} {
		if !modelStepAssetKind(kind) {
			t.Fatalf("modelStepAssetKind(%q) = false", kind)
		}
	}
	for _, kind := range []string{"", "document", "IMAGE", "file "} {
		if modelStepAssetKind(kind) {
			t.Fatalf("modelStepAssetKind(%q) = true, want refusal", kind)
		}
	}
}
