package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agent/approval"
	"bashart/backend/capability/agent/route"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/migrations"
	critiqueapi "bashart/backend/modules/critique/api"
	critiqueagent "bashart/backend/modules/critique/surface/agent"

	_ "modernc.org/sqlite"
)

type toolTestProvider struct {
	mu    sync.Mutex
	calls []string
	specs []toolapi.Spec
}

func (p *toolTestProvider) Tools() []toolapi.Spec { return append([]toolapi.Spec(nil), p.specs...) }
func (p *toolTestProvider) Invoke(_ context.Context, call toolapi.Call) (toolapi.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, call.IdemKey)
	var args struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(call.Args, &args)
	return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: "echo:" + args.Text}}}, nil
}

func TestAgentToolBatchApprovalAdvanceReceiptAndReplay(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-tools.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(store.Deps{DB: store.WrapSQL(db), Dialect: store.SQLite,
		Now: func() time.Time { return now }, NewID: func() (string, error) { return "id_fixed", nil },
		OwnerGate: agentUnitOwnerGate{}, RunOccupancy: agentUnitOccupancy{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRun(ctx, store.Run{ID: "run_tools", SessionID: "sess_tools", UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "def_tools", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	readSchema := json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`)
	writeSchema := json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`)
	snapshot := map[string]any{
		"run_id": "run_tools", "owner_user_id": "alice", "definition_id": "def_tools", "definition_version": 1,
		"scope": map[string]any{"type": "drama", "id": "work_1"},
		"tools": []any{
			map[string]any{"name": "demo.echo.run", "version": 1, "input_schema": readSchema, "write": false, "approval": "none"},
			map[string]any{"name": "demo.paid.write", "version": 1, "input_schema": writeSchema, "write": true, "approval": "always"},
		},
	}
	rawSnapshot, _ := json.Marshal(snapshot)
	if err := st.SaveRunSnapshot(ctx, "alice", "run_tools", string(rawSnapshot)); err != nil {
		t.Fatal(err)
	}
	provider := &toolTestProvider{specs: []toolapi.Spec{
		{Name: "demo.echo.run", Version: 1, InputSchema: readSchema, Approval: toolapi.ApprovalNone},
		{Name: "demo.paid.write", Version: 1, InputSchema: writeSchema, Write: true, Approval: toolapi.ApprovalAlways},
	}}
	catalog, err := route.New(route.Deps{Providers: []toolapi.Provider{provider}})
	if err != nil {
		t.Fatal(err)
	}
	runner, err := newAgentToolRunner(catalog, st, func() time.Time { return now }, func() (string, error) { return "id_fixed", nil })
	if err != nil {
		t.Fatal(err)
	}
	batchIn := func(batchID string, callID, name, args string) workerhttp.ToolBatchInput {
		return workerhttp.ToolBatchInput{WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_tools",
			LeaseID: "task_run", ScopeType: "drama", ScopeID: "work_1", DefinitionID: "def_tools",
			DefinitionVersion: 1, BatchID: batchID, StepID: "ms_1",
			Calls: []workerhttp.ToolCall{{CallID: callID, Name: name, Args: json.RawMessage(args)}}}
	}
	// Read-only tool executes once; replay returns stored result with no new call.
	readBatch := batchIn("batch_read", "call_1", "demo.echo.run", `{"text":"hi"}`)
	batchRes, err := runner.ToolBatch(ctx, readBatch)
	if err != nil || len(batchRes.Decisions) != 1 || batchRes.Decisions[0].Status != "execute" {
		t.Fatalf("read ToolBatch = %+v %v", batchRes, err)
	}
	adv, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_read", AfterIndex: 0})
	if err != nil || adv.Status != "complete" || len(adv.Results) != 1 || adv.Results[0].Status != "ok" ||
		len(adv.Results[0].Content) != 1 || adv.Results[0].Content[0].Text != "echo:hi" {
		t.Fatalf("read ToolAdvance = %+v %v", adv, err)
	}
	if len(provider.calls) != 1 {
		t.Fatalf("provider calls = %v", provider.calls)
	}
	if replay, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_read", AfterIndex: 0}); err != nil ||
		len(replay.Results) != 1 || replay.Results[0].Status != "ok" || replay.Results[0].Content[0].Text != "echo:hi" ||
		len(provider.calls) != 1 {
		t.Fatalf("read replay = %+v calls=%v err=%v", replay, provider.calls, err)
	}
	if _, err := runner.ToolBatch(ctx, batchIn("batch_read", "call_1", "demo.echo.run", `{"text":"different"}`)); err == nil {
		t.Fatal("same batch id with different call args must conflict")
	}
	// Write tool requires approval and stops before execution.
	writeBatch := batchIn("batch_write", "call_w", "demo.paid.write", `{"text":"paid"}`)
	writeRes, err := runner.ToolBatch(ctx, writeBatch)
	if err != nil || len(writeRes.Decisions) != 1 || writeRes.Decisions[0].Status != "pending_approval" ||
		writeRes.Decisions[0].ApprovalID == "" {
		t.Fatalf("write ToolBatch = %+v %v", writeRes, err)
	}
	approvalID := writeRes.Decisions[0].ApprovalID
	pending, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_write", AfterIndex: 0})
	if err != nil || pending.Status != "pending_approval" || pending.Approval == nil || pending.Approval.ApprovalID != approvalID ||
		len(pending.Results) != 1 || pending.Results[0].Status != "pending_approval" || len(provider.calls) != 1 {
		t.Fatalf("pending ToolAdvance = %+v calls=%v err=%v", pending, provider.calls, err)
	}
	if _, err := st.DecideApproval(ctx, "alice", approvalID, "approve", "approve-1"); err != nil {
		t.Fatalf("DecideApproval: %v", err)
	}
	approved, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_write", AfterIndex: 0})
	if err != nil || approved.Status != "complete" || len(approved.Results) != 1 || approved.Results[0].Status != "ok" ||
		approved.Results[0].Content[0].Text != "echo:paid" || len(provider.calls) != 2 {
		t.Fatalf("approved ToolAdvance = %+v calls=%v err=%v", approved, provider.calls, err)
	}
	if replay, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_write", AfterIndex: 0}); err != nil ||
		len(replay.Results) != 1 || replay.Results[0].Status != "ok" || len(provider.calls) != 2 {
		t.Fatalf("approved replay = %+v calls=%v err=%v", replay, provider.calls, err)
	}
	// Denied approval never invokes the provider.
	denyBatch := batchIn("batch_deny", "call_deny", "demo.paid.write", `{"text":"deny"}`)
	denyRes, err := runner.ToolBatch(ctx, denyBatch)
	if err != nil || denyRes.Decisions[0].Status != "pending_approval" {
		t.Fatalf("deny ToolBatch = %+v %v", denyRes, err)
	}
	if _, err := st.DecideApproval(ctx, "alice", denyRes.Decisions[0].ApprovalID, "deny", "deny-1"); err != nil {
		t.Fatal(err)
	}
	denied, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_deny", AfterIndex: 0})
	if err != nil || denied.Status != "denied" || len(denied.Results) != 1 || denied.Results[0].Status != "denied" ||
		len(provider.calls) != 2 {
		t.Fatalf("denied ToolAdvance = %+v calls=%v err=%v", denied, provider.calls, err)
	}
	// Invalid args fail strict schema validation before a receipt/provider call.
	invalid := batchIn("batch_invalid", "call_invalid", "demo.echo.run", `{"bogus":true}`)
	if _, err := runner.ToolBatch(ctx, invalid); err != nil {
		t.Fatalf("invalid ToolBatch: %v", err)
	}
	invalidAdv, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_invalid", AfterIndex: 0})
	if err != nil || len(invalidAdv.Results) != 1 || invalidAdv.Results[0].Status != "error" ||
		invalidAdv.Results[0].Error == nil || invalidAdv.Results[0].Error.Class != "invalid" || len(provider.calls) != 2 {
		t.Fatalf("invalid args advance = %+v calls=%v err=%v", invalidAdv, provider.calls, err)
	}
	// Unknown frozen tool is denied, not substituted from the live catalog.
	unknown := batchIn("batch_unknown", "call_unknown", "demo.unknown.run", `{}`)
	unknownRes, err := runner.ToolBatch(ctx, unknown)
	if err != nil || unknownRes.Decisions[0].Status != "denied" {
		t.Fatalf("unknown ToolBatch = %+v %v", unknownRes, err)
	}
	unknownAdv, err := runner.ToolAdvance(ctx, workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: "alice",
		RunID: "run_tools", LeaseID: "task_run", BatchID: "batch_unknown", AfterIndex: 0})
	if err != nil || unknownAdv.Status != "denied" || len(unknownAdv.Results) != 1 || unknownAdv.Results[0].Status != "denied" {
		t.Fatalf("unknown advance = %+v err=%v", unknownAdv, err)
	}
	// The receipt journal is the durable idempotency record for each call.
	receipts, err := st.ListPendingReceipts(ctx, "alice", "run_tools")
	if err != nil || len(receipts) != 0 {
		t.Fatalf("pending receipts = %+v %v", receipts, err)
	}
}

// --- Shared fixtures for the approval-policy, resume and receipt-recovery tests. ---

const (
	toolTestRunID       = "run_tools"
	toolTestLeaseID     = "task_run"
	toolTestOwner       = "alice"
	toolTestDefinition  = "def_tools"
	toolTestTargetKind  = "drama"
	toolTestTargetID    = "work_1"
	toolTestTextJSON    = `{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`
	toolTestEchoTool    = "demo.echo.run"
	toolTestPaidTool    = "demo.paid.write"
	toolTestPolicyRead  = "demo.policy.read"
	toolTestPolicyWrite = "demo.policy.write"
	toolTestEffectWrite = "demo.effect.write"
	toolTestEffectRead  = "demo.effect.read"
)

type toolTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *toolTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *toolTestClock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

func (c *toolTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type toolTestPolicy struct {
	decision approval.PolicyDecision
	err      error
	calls    []approval.PolicyRequest
}

func (p *toolTestPolicy) Decide(_ context.Context, req approval.PolicyRequest) (approval.PolicyDecision, error) {
	p.calls = append(p.calls, req)
	return p.decision, p.err
}

func toolTestTextSchema() json.RawMessage { return json.RawMessage(toolTestTextJSON) }

func toolTestSpecs(tools ...string) []toolapi.Spec {
	specs := make([]toolapi.Spec, 0, len(tools))
	for _, name := range tools {
		switch name {
		case toolTestEchoTool, toolTestEffectRead:
			specs = append(specs, toolapi.Spec{Name: toolapi.Name(name), Version: 1, InputSchema: toolTestTextSchema(),
				Write: false, Approval: toolapi.ApprovalNone})
		case toolTestPolicyRead:
			specs = append(specs, toolapi.Spec{Name: toolapi.Name(name), Version: 1, InputSchema: toolTestTextSchema(),
				Write: false, Approval: toolapi.ApprovalByPolicy})
		case toolTestPolicyWrite:
			specs = append(specs, toolapi.Spec{Name: toolapi.Name(name), Version: 1, InputSchema: toolTestTextSchema(),
				Write: true, Approval: toolapi.ApprovalByPolicy})
		case toolTestPaidTool, toolTestEffectWrite:
			specs = append(specs, toolapi.Spec{Name: toolapi.Name(name), Version: 1, InputSchema: toolTestTextSchema(),
				Write: true, Approval: toolapi.ApprovalAlways})
		default:
			panic("unknown tool test spec: " + name)
		}
	}
	return specs
}

func frozenToolsFromSpecs(specs []toolapi.Spec) []map[string]any {
	tools := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		tools = append(tools, map[string]any{
			"name": spec.Name, "version": spec.Version, "input_schema": spec.InputSchema,
			"write": spec.Write, "approval": spec.Approval.String(),
		})
	}
	return tools
}

type toolTestEnv struct {
	t        *testing.T
	ctx      context.Context
	clock    *toolTestClock
	db       *sql.DB
	st       *store.S
	runID    string
	provider toolapi.Provider
	tools    []map[string]any
}

func newToolTestEnv(t *testing.T, runID string, provider toolapi.Provider, tools []map[string]any) *toolTestEnv {
	t.Helper()
	clock := &toolTestClock{now: time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-tools-"+runID+".db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	st, err := store.New(store.Deps{DB: store.WrapSQL(db), Dialect: store.SQLite, Now: clock.Now,
		NewID:     func() (string, error) { return "id_fixed", nil },
		OwnerGate: agentUnitOwnerGate{}, RunOccupancy: agentUnitOccupancy{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRun(context.Background(), store.Run{ID: runID, SessionID: "sess_" + runID, UserID: toolTestOwner,
		ScopeType: toolTestTargetKind, ScopeID: toolTestTargetID, DefinitionID: toolTestDefinition, DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"run_id": runID, "owner_user_id": toolTestOwner, "definition_id": toolTestDefinition, "definition_version": 1,
		"scope": map[string]any{"type": toolTestTargetKind, "id": toolTestTargetID}, "tools": tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRunSnapshot(context.Background(), toolTestOwner, runID, string(raw)); err != nil {
		t.Fatal(err)
	}
	return &toolTestEnv{t: t, ctx: context.Background(), clock: clock, db: db, st: st, runID: runID, provider: provider, tools: tools}
}

func newToolTestRunner(t *testing.T, env *toolTestEnv, policy approval.Policy) *agentToolRunner {
	t.Helper()
	catalog, err := route.New(route.Deps{Providers: []toolapi.Provider{env.provider}})
	if err != nil {
		t.Fatal(err)
	}
	runner, err := newAgentToolRunnerWithDeps(agentToolRunnerDeps{
		Catalog: catalog, Store: env.st, Now: env.clock.Now, NewID: func() (string, error) { return "id_fixed", nil }, Policy: policy,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func (e *toolTestEnv) batchInput(batchID, stepID string, calls ...workerhttp.ToolCall) workerhttp.ToolBatchInput {
	return workerhttp.ToolBatchInput{WorkerID: "worker-1", OwnerUserID: toolTestOwner, RunID: e.runID,
		LeaseID: toolTestLeaseID, ScopeType: toolTestTargetKind, ScopeID: toolTestTargetID,
		DefinitionID: toolTestDefinition, DefinitionVersion: 1, BatchID: batchID, StepID: stepID, Calls: calls}
}

func (e *toolTestEnv) advanceInput(batchID string, afterIndex int64) workerhttp.ToolAdvanceInput {
	return workerhttp.ToolAdvanceInput{WorkerID: "worker-1", OwnerUserID: toolTestOwner, RunID: e.runID,
		LeaseID: toolTestLeaseID, BatchID: batchID, AfterIndex: afterIndex}
}

func testToolCall(callID, name, text string) workerhttp.ToolCall {
	return workerhttp.ToolCall{CallID: callID, Name: name, Args: json.RawMessage(fmt.Sprintf(`{"text":%q}`, text))}
}

// effectProvider models a side-effecting domain tool. It can behave
// idempotently (same IdemKey returns the committed result and does not repeat
// the side effect), and it implements the optional reconciliation port. The
// plain wrapper below hides Reconcile to model a non-reconcilable provider.
type effectProvider struct {
	mu             sync.Mutex
	specs          []toolapi.Spec
	committed      map[string]toolapi.Result
	invokes        map[string]int
	sideEffects    int
	idempotent     bool
	failInvoke     error
	reconcileMode  string // ""/"reinvoke", "lookup", "not_found", "error"
	reconcileCalls int
}

func newEffectProvider(specs []toolapi.Spec, idempotent bool) *effectProvider {
	return &effectProvider{specs: specs, committed: map[string]toolapi.Result{}, invokes: map[string]int{}, idempotent: idempotent}
}

func (p *effectProvider) Tools() []toolapi.Spec { return append([]toolapi.Spec(nil), p.specs...) }

func (p *effectProvider) Invoke(_ context.Context, call toolapi.Call) (toolapi.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.invokes[call.IdemKey]++
	if p.failInvoke != nil {
		return toolapi.Result{}, p.failInvoke
	}
	if p.idempotent {
		if result, ok := p.committed[call.IdemKey]; ok {
			return result, nil
		}
	}
	var args struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(call.Args, &args)
	p.sideEffects++
	result := toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: "effect:" + args.Text}}}
	p.committed[call.IdemKey] = result
	return result, nil
}

func (p *effectProvider) Reconcile(ctx context.Context, call toolapi.Call) (toolapi.Result, bool, error) {
	p.mu.Lock()
	p.reconcileCalls++
	mode := p.reconcileMode
	p.mu.Unlock()
	switch mode {
	case "not_found":
		return toolapi.Result{}, false, nil
	case "error":
		return toolapi.Result{}, false, errors.New("reconcile backend unavailable")
	case "lookup":
		p.mu.Lock()
		result, ok := p.committed[call.IdemKey]
		p.mu.Unlock()
		return result, ok, nil
	default:
		// Idempotent re-invocation: an already committed call returns the same
		// result without a second side effect.
		result, err := p.Invoke(ctx, call)
		if err != nil {
			return toolapi.Result{}, false, err
		}
		return result, true, nil
	}
}

// plainEffectProvider exposes only the base provider contract: it has no
// Reconcile method, so an intent receipt can never be re-dispatched or
// reconciled for it.
type plainEffectProvider struct{ inner *effectProvider }

func (p *plainEffectProvider) Tools() []toolapi.Spec { return p.inner.Tools() }
func (p *plainEffectProvider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	return p.inner.Invoke(ctx, call)
}

func toolDecisionStatuses(res workerhttp.ToolBatchResult) []string {
	out := make([]string, 0, len(res.Decisions))
	for _, d := range res.Decisions {
		out = append(out, d.Status)
	}
	return out
}

func TestAgentToolByPolicyDecisionClassification(t *testing.T) {
	ctx := context.Background()
	specs := toolTestSpecs(toolTestEchoTool, toolTestPolicyRead, toolTestPolicyWrite, toolTestPaidTool)

	t.Run("policy allow executes explicit by_policy calls and always still asks", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_policy_allow", provider, frozenToolsFromSpecs(specs))
		policy := &toolTestPolicy{decision: approval.PolicyAllow}
		runner := newToolTestRunner(t, env, policy)
		batch := env.batchInput("batch_policy", "ms_1",
			testToolCall("c1", toolTestEchoTool, "one"), testToolCall("c2", toolTestPolicyRead, "two"),
			testToolCall("c3", toolTestPolicyWrite, "three"), testToolCall("c4", toolTestPaidTool, "four"))
		res, err := runner.ToolBatch(ctx, batch)
		if err != nil {
			t.Fatalf("ToolBatch: %v", err)
		}
		want := []string{"execute", "execute", "execute", "pending_approval"}
		if got := toolDecisionStatuses(res); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("decisions = %v, want %v", got, want)
		}
		if res.Decisions[3].ApprovalID == "" || res.Decisions[0].ApprovalID != "" || res.Decisions[1].ApprovalID != "" || res.Decisions[2].ApprovalID != "" {
			t.Fatalf("only the always tool may create an approval: %+v", res.Decisions)
		}
		// The policy is consulted exactly for the two by_policy calls, with the
		// trusted binding of the exact call and its frozen write flag.
		if len(policy.calls) != 2 {
			t.Fatalf("policy calls = %d, want 2", len(policy.calls))
		}
		first := policy.calls[0]
		if first.Write || first.Binding.OwnerUserID != toolTestOwner || first.Binding.RunID != "run_policy_allow" ||
			first.Binding.OperationID != "batch_policy:c2" || first.Binding.TargetKind != toolTestTargetKind ||
			first.Binding.TargetID != toolTestTargetID || first.Binding.DefinitionID != toolTestDefinition ||
			first.Binding.DefinitionVersion != 1 || first.Binding.ToolName != toolTestPolicyRead ||
			first.Binding.ToolVersion != 1 || first.Binding.CallDigest != argsDigest([]byte(`{"text":"two"}`)) {
			t.Fatalf("read policy binding = %+v", first.Binding)
		}
		second := policy.calls[1]
		if !second.Write || second.Binding.OperationID != "batch_policy:c3" || second.Binding.ToolName != toolTestPolicyWrite ||
			second.Binding.CallDigest != argsDigest([]byte(`{"text":"three"}`)) {
			t.Fatalf("write policy binding = %+v", second)
		}
		// Advance executes the allowed prefix and stops at the always tool.
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_policy", 0))
		if err != nil || adv.Status != "pending_approval" || adv.NextIndex != 3 || len(adv.Results) != 4 ||
			adv.Results[0].Status != "ok" || adv.Results[1].Status != "ok" || adv.Results[2].Status != "ok" ||
			adv.Results[3].Status != "pending_approval" || adv.Approval == nil {
			t.Fatalf("pending advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 3 {
			t.Fatalf("provider calls after allowed prefix = %d, want 3", calls)
		}
		// The by_policy allow is re-confirmed at execution time for c2 and c3.
		if len(policy.calls) != 4 {
			t.Fatalf("policy calls after execution = %d, want 4 (classify + execute-time recheck)", len(policy.calls))
		}
		// Approving the always tool resumes and executes only that call; the
		// allowed prefix and its policy decision are not re-consulted again.
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, res.Decisions[3].ApprovalID, "approve", "approve-policy"); err != nil {
			t.Fatal(err)
		}
		adv, err = runner.ToolAdvance(ctx, env.advanceInput("batch_policy", 0))
		if err != nil || adv.Status != "complete" || adv.NextIndex != 4 || len(adv.Results) != 4 || adv.Results[3].Status != "ok" {
			t.Fatalf("approved advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls = len(provider.calls)
		provider.mu.Unlock()
		if calls != 4 || len(policy.calls) != 4 {
			t.Fatalf("after approval provider=%d policy=%d, want 4/4", calls, len(policy.calls))
		}
	})

	t.Run("policy allow is re-evaluated before execution and a later denial blocks", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_policy_late_deny", provider, frozenToolsFromSpecs(specs))
		policy := &toolTestPolicy{decision: approval.PolicyAllow}
		runner := newToolTestRunner(t, env, policy)
		res, err := runner.ToolBatch(ctx, env.batchInput("batch_late", "ms_1", testToolCall("c1", toolTestPolicyWrite, "late")))
		if err != nil || len(res.Decisions) != 1 || res.Decisions[0].Status != "execute" {
			t.Fatalf("late-deny ToolBatch = %+v err=%v", res, err)
		}
		// The policy is revoked after classification but before execution.
		policy.decision = approval.PolicyDeny
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_late", 0))
		if err != nil || adv.Status != "denied" || adv.NextIndex != 1 || len(adv.Results) != 1 ||
			adv.Results[0].Status != "denied" || adv.Results[0].Error == nil {
			t.Fatalf("late-deny advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 0 {
			t.Fatalf("late policy denial still executed the tool: calls=%d", calls)
		}
	})

	t.Run("missing policy requires explicit approval for by_policy", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_policy_absent", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		batch := env.batchInput("batch_absent", "ms_1",
			testToolCall("c1", toolTestEchoTool, "one"), testToolCall("c2", toolTestPolicyRead, "two"),
			testToolCall("c3", toolTestPolicyWrite, "three"), testToolCall("c4", toolTestPaidTool, "four"))
		res, err := runner.ToolBatch(ctx, batch)
		if err != nil {
			t.Fatalf("ToolBatch: %v", err)
		}
		want := []string{"execute", "pending_approval", "pending_approval", "pending_approval"}
		if got := toolDecisionStatuses(res); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("decisions = %v, want %v", got, want)
		}
		for i := 1; i <= 3; i++ {
			if res.Decisions[i].ApprovalID == "" {
				t.Fatalf("decision %d has no durable approval: %+v", i, res.Decisions[i])
			}
		}
		approvals, err := env.st.ListRunApprovals(ctx, toolTestOwner, env.runID)
		if err != nil || len(approvals) != 3 {
			t.Fatalf("approvals = %d err=%v, want 3", len(approvals), err)
		}
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_absent", 0))
		if err != nil || adv.Status != "pending_approval" || adv.NextIndex != 1 || adv.Approval == nil ||
			adv.Approval.ApprovalID != res.Decisions[1].ApprovalID || len(adv.Results) != 2 ||
			adv.Results[1].Status != "pending_approval" {
			t.Fatalf("advance with missing policy = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 1 {
			t.Fatalf("provider calls = %d, want only the read-only echo (1)", calls)
		}
	})

	t.Run("policy deny denies without approval row or execution", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_policy_deny", provider, frozenToolsFromSpecs(specs))
		policy := &toolTestPolicy{decision: approval.PolicyDeny}
		runner := newToolTestRunner(t, env, policy)
		batch := env.batchInput("batch_deny_policy", "ms_1",
			testToolCall("c1", toolTestEchoTool, "one"), testToolCall("c2", toolTestPolicyRead, "two"),
			testToolCall("c3", toolTestPolicyWrite, "three"), testToolCall("c4", toolTestPaidTool, "four"))
		res, err := runner.ToolBatch(ctx, batch)
		if err != nil {
			t.Fatalf("ToolBatch: %v", err)
		}
		want := []string{"execute", "denied", "denied", "pending_approval"}
		if got := toolDecisionStatuses(res); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("decisions = %v, want %v", got, want)
		}
		if res.Decisions[1].ApprovalID != "" || res.Decisions[2].ApprovalID != "" || res.Decisions[1].Reason == "" {
			t.Fatalf("policy-denied decisions = %+v", res.Decisions)
		}
		if len(policy.calls) != 2 {
			t.Fatalf("policy calls = %d, want 2", len(policy.calls))
		}
		approvals, err := env.st.ListRunApprovals(ctx, toolTestOwner, env.runID)
		if err != nil || len(approvals) != 1 {
			t.Fatalf("approvals = %d err=%v, want only the always approval", len(approvals), err)
		}
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_deny_policy", 0))
		if err != nil || adv.Status != "denied" || adv.NextIndex != 2 || len(adv.Results) != 2 ||
			adv.Results[1].Status != "denied" || adv.Results[1].Error == nil || adv.Results[1].Error.Class != "denied" {
			t.Fatalf("advance after policy deny = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 1 {
			t.Fatalf("provider calls = %d, want 1 (only echo)", calls)
		}
	})

	t.Run("policy error and unknown decision fail closed as deny", func(t *testing.T) {
		spec := toolTestSpecs(toolTestPolicyWrite)
		for name, policy := range map[string]*toolTestPolicy{
			"error":   {err: errors.New("policy backend unavailable")},
			"unknown": {decision: approval.PolicyDecision("maybe")},
		} {
			provider := &toolTestProvider{specs: spec}
			env := newToolTestEnv(t, "run_policy_"+name, provider, frozenToolsFromSpecs(spec))
			runner := newToolTestRunner(t, env, policy)
			res, err := runner.ToolBatch(ctx, env.batchInput("batch_"+name, "ms_1", testToolCall("c1", toolTestPolicyWrite, "x")))
			if err != nil {
				t.Fatalf("%s ToolBatch: %v", name, err)
			}
			if len(res.Decisions) != 1 || res.Decisions[0].Status != "denied" || res.Decisions[0].Reason == "" {
				t.Fatalf("%s decisions = %+v, want denied", name, res.Decisions)
			}
			adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_"+name, 0))
			if err != nil || adv.Status != "denied" || len(adv.Results) != 1 || adv.Results[0].Status != "denied" {
				t.Fatalf("%s advance = %+v err=%v", name, adv, err)
			}
			provider.mu.Lock()
			calls := len(provider.calls)
			provider.mu.Unlock()
			if calls != 0 {
				t.Fatalf("%s provider calls = %d, want 0", name, calls)
			}
		}
	})

	t.Run("divergent frozen snapshot cannot downgrade write or always tools", func(t *testing.T) {
		specs := toolTestSpecs(toolTestEchoTool, toolTestPaidTool)
		provider := &toolTestProvider{specs: specs}
		schema := toolTestTextSchema()
		tampered := []map[string]any{
			{"name": toolTestEchoTool, "version": 1, "input_schema": schema, "write": true, "approval": "none"},
			{"name": toolTestPaidTool, "version": 1, "input_schema": schema, "write": false, "approval": "none"},
			{"name": "demo.ghost.write", "version": 1, "input_schema": schema, "write": true, "approval": "always"},
		}
		env := newToolTestEnv(t, "run_policy_tamper", provider, tampered)
		runner := newToolTestRunner(t, env, &toolTestPolicy{decision: approval.PolicyAllow})
		res, err := runner.ToolBatch(ctx, env.batchInput("batch_tamper", "ms_1",
			testToolCall("c1", toolTestEchoTool, "one"), testToolCall("c2", toolTestPaidTool, "two"), testToolCall("c3", "demo.ghost.write", "three")))
		if err != nil {
			t.Fatalf("ToolBatch: %v", err)
		}
		for i, d := range res.Decisions {
			if d.Status != "denied" || d.Reason == "" {
				t.Fatalf("tampered decision %d = %+v, want denied with reason", i, d)
			}
		}
		approvals, err := env.st.ListRunApprovals(ctx, toolTestOwner, env.runID)
		if err != nil || len(approvals) != 0 {
			t.Fatalf("approvals = %d err=%v, want 0", len(approvals), err)
		}
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_tamper", 0))
		if err != nil || adv.Status != "denied" || adv.NextIndex != 1 || len(adv.Results) != 1 || adv.Results[0].Status != "denied" {
			t.Fatalf("tampered advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 0 {
			t.Fatalf("tampered snapshot executed %d tools", calls)
		}
	})
}

func TestAgentToolApprovalTTLExpiryRevocationAndCancelBeforeResume(t *testing.T) {
	ctx := context.Background()
	t.Run("expiry uses the injected clock and exact TTL boundary", func(t *testing.T) {
		specs := toolTestSpecs(toolTestPaidTool)
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_ttl", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		t0 := env.clock.Now()
		// Two independent approvals created at t0: one is resumed just before
		// the 30 minute TTL, the other exactly at expiry.
		before, err := runner.ToolBatch(ctx, env.batchInput("batch_before", "ms_1", testToolCall("c_before", toolTestPaidTool, "before")))
		if err != nil || before.Decisions[0].Status != "pending_approval" {
			t.Fatalf("before ToolBatch = %+v %v", before, err)
		}
		atExpiry, err := runner.ToolBatch(ctx, env.batchInput("batch_expiry", "ms_1", testToolCall("c_expiry", toolTestPaidTool, "expiry")))
		if err != nil || atExpiry.Decisions[0].Status != "pending_approval" {
			t.Fatalf("expiry ToolBatch = %+v %v", atExpiry, err)
		}
		for i, decision := range []workerhttp.ToolBatchDecision{before.Decisions[0], atExpiry.Decisions[0]} {
			if _, err := env.st.DecideApproval(ctx, toolTestOwner, decision.ApprovalID, "approve", fmt.Sprintf("approve-ttl-%d", i)); err != nil {
				t.Fatalf("approve %d: %v", i, err)
			}
		}
		// 29m59s: still within the 30m TTL, executes once.
		env.clock.Set(t0.Add(30*time.Minute - time.Second))
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_before", 0))
		if err != nil || adv.Status != "complete" || adv.NextIndex != 1 || len(adv.Results) != 1 || adv.Results[0].Status != "ok" {
			t.Fatalf("advance before expiry = %+v err=%v", adv, err)
		}
		// Exactly at 30m: the approval is expired and the write is denied.
		env.clock.Set(t0.Add(30 * time.Minute))
		adv, err = runner.ToolAdvance(ctx, env.advanceInput("batch_expiry", 0))
		if err != nil || adv.Status != "denied" || adv.NextIndex != 1 || len(adv.Results) != 1 ||
			adv.Results[0].Status != "denied" || adv.Results[0].Error == nil || !strings.Contains(adv.Results[0].Error.Message, "expired") {
			t.Fatalf("advance at expiry = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 1 {
			t.Fatalf("provider calls = %d, want 1", calls)
		}
		// The denied decision is persisted once; a later replay never executes it.
		replay, err := runner.ToolAdvance(ctx, env.advanceInput("batch_expiry", 0))
		if err != nil || replay.Status != "denied" || len(replay.Results) != 1 || replay.Results[0].Status != "denied" {
			t.Fatalf("expired replay = %+v err=%v", replay, err)
		}
		provider.mu.Lock()
		calls = len(provider.calls)
		provider.mu.Unlock()
		if calls != 1 {
			t.Fatalf("expired replay executed again: calls=%d", calls)
		}
	})

	t.Run("revocation or denial before resume is denied at execution time", func(t *testing.T) {
		specs := toolTestSpecs(toolTestPaidTool)
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_revoke", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		// Approved then revoked (for example an execution-time cancel): the row
		// is no longer 'approved' at advance time and must not execute.
		revoked, err := runner.ToolBatch(ctx, env.batchInput("batch_revoked", "ms_1", testToolCall("c_revoked", toolTestPaidTool, "revoked")))
		if err != nil || revoked.Decisions[0].Status != "pending_approval" {
			t.Fatalf("revoked ToolBatch = %+v %v", revoked, err)
		}
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, revoked.Decisions[0].ApprovalID, "approve", "approve-revoked"); err != nil {
			t.Fatal(err)
		}
		if _, err := env.db.ExecContext(ctx, `UPDATE agent_approvals SET status='revoked' WHERE id=?`, revoked.Decisions[0].ApprovalID); err != nil {
			t.Fatal(err)
		}
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_revoked", 0))
		if err != nil || adv.Status != "denied" || len(adv.Results) != 1 || adv.Results[0].Status != "denied" ||
			adv.Results[0].Error == nil || adv.Results[0].Error.Class != "denied" {
			t.Fatalf("revoked advance = %+v err=%v", adv, err)
		}
		// Explicit user denial before resume.
		denied, err := runner.ToolBatch(ctx, env.batchInput("batch_denied_user", "ms_1", testToolCall("c_denied", toolTestPaidTool, "denied")))
		if err != nil || denied.Decisions[0].Status != "pending_approval" {
			t.Fatalf("deny ToolBatch = %+v %v", denied, err)
		}
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, denied.Decisions[0].ApprovalID, "deny", "deny-user"); err != nil {
			t.Fatal(err)
		}
		adv, err = runner.ToolAdvance(ctx, env.advanceInput("batch_denied_user", 0))
		if err != nil || adv.Status != "denied" || len(adv.Results) != 1 || adv.Results[0].Status != "denied" {
			t.Fatalf("denied advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 0 {
			t.Fatalf("provider calls = %d, want 0", calls)
		}
	})

	t.Run("run cancellation before resume prevents execution", func(t *testing.T) {
		specs := toolTestSpecs(toolTestPaidTool)
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_canceled", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		res, err := runner.ToolBatch(ctx, env.batchInput("batch_cancel", "ms_1", testToolCall("c_cancel", toolTestPaidTool, "cancel")))
		if err != nil || res.Decisions[0].Status != "pending_approval" {
			t.Fatalf("ToolBatch = %+v %v", res, err)
		}
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, res.Decisions[0].ApprovalID, "approve", "approve-cancel"); err != nil {
			t.Fatal(err)
		}
		if status, err := env.st.CancelRun(ctx, toolTestOwner, env.runID, "canceled while waiting"); err != nil || status != "canceled" {
			t.Fatalf("CancelRun = %q %v", status, err)
		}
		if _, err := runner.ToolAdvance(ctx, env.advanceInput("batch_cancel", 0)); func() bool {
			var fe *workerhttp.FrameError
			return !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost
		}() {
			t.Fatalf("advance after cancel = %v, want lease lost", err)
		}
		provider.mu.Lock()
		calls := len(provider.calls)
		provider.mu.Unlock()
		if calls != 0 {
			t.Fatalf("provider calls after cancel = %d, want 0", calls)
		}
	})
}

func TestAgentToolApproveThenResumeDoesNotRepeatCompletedCalls(t *testing.T) {
	ctx := context.Background()
	specs := toolTestSpecs(toolTestEchoTool, toolTestPaidTool)
	provider := &toolTestProvider{specs: specs}
	env := newToolTestEnv(t, "run_resume", provider, frozenToolsFromSpecs(specs))
	runner := newToolTestRunner(t, env, nil)
	batch := env.batchInput("batch_resume", "ms_1",
		testToolCall("c1", toolTestEchoTool, "one"), testToolCall("c2", toolTestPaidTool, "two"),
		testToolCall("c3", toolTestEchoTool, "three"))
	res, err := runner.ToolBatch(ctx, batch)
	if err != nil {
		t.Fatalf("ToolBatch: %v", err)
	}
	if got := toolDecisionStatuses(res); strings.Join(got, ",") != "execute,pending_approval,execute" {
		t.Fatalf("decisions = %v", got)
	}
	// First advance: c1 runs, then the batch stops at the pending c2.
	first, err := runner.ToolAdvance(ctx, env.advanceInput("batch_resume", 0))
	if err != nil || first.Status != "pending_approval" || first.NextIndex != 1 || len(first.Results) != 2 ||
		first.Results[0].Status != "ok" || first.Results[1].Status != "pending_approval" {
		t.Fatalf("first advance = %+v err=%v", first, err)
	}
	if _, err := env.st.DecideApproval(ctx, toolTestOwner, res.Decisions[1].ApprovalID, "approve", "approve-resume"); err != nil {
		t.Fatal(err)
	}
	// A new runner models a restarted process loading only durable state.
	restarted := newToolTestRunner(t, env, nil)
	resumed, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_resume", 0))
	if err != nil || resumed.Status != "complete" || resumed.NextIndex != 3 || len(resumed.Results) != 3 {
		t.Fatalf("resumed advance = %+v err=%v", resumed, err)
	}
	for i, want := range []string{"echo:one", "echo:two", "echo:three"} {
		if resumed.Results[i].Status != "ok" || len(resumed.Results[i].Content) != 1 || resumed.Results[i].Content[0].Text != want {
			t.Fatalf("resumed result %d = %+v, want %q", i, resumed.Results[i], want)
		}
	}
	provider.mu.Lock()
	keys := append([]string(nil), provider.calls...)
	provider.mu.Unlock()
	if len(keys) != 3 {
		t.Fatalf("provider calls = %v, want exactly 3 (c1 once, c2 once, c3 once)", keys)
	}
	seen := map[string]int{}
	for _, key := range keys {
		seen[key]++
	}
	if len(seen) != 3 {
		t.Fatalf("operation keys = %v, want one per call", seen)
	}
	for key, n := range seen {
		if n != 1 {
			t.Fatalf("operation key %s invoked %d times", key, n)
		}
	}
	// Duplicate advance replay returns the same final results and never calls
	// the provider again.
	replay, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_resume", 0))
	if err != nil || replay.Status != "complete" || replay.NextIndex != 3 || len(replay.Results) != 3 {
		t.Fatalf("replay advance = %+v err=%v", replay, err)
	}
	provider.mu.Lock()
	afterReplay := len(provider.calls)
	provider.mu.Unlock()
	if afterReplay != 3 {
		t.Fatalf("replay invoked provider again: calls=%d", afterReplay)
	}
	// Recovery from the first unfinished index (after_index=2) returns only the
	// remaining call and preserves the absolute next_index.
	fromTwo, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_resume", 2))
	if err != nil || fromTwo.Status != "complete" || fromTwo.NextIndex != 3 || len(fromTwo.Results) != 1 ||
		fromTwo.Results[0].CallID != "c3" || fromTwo.Results[0].Content[0].Text != "echo:three" {
		t.Fatalf("advance from index 2 = %+v err=%v", fromTwo, err)
	}
	provider.mu.Lock()
	afterResume := len(provider.calls)
	provider.mu.Unlock()
	if afterResume != 3 {
		t.Fatalf("resume from index 2 invoked provider: calls=%d", afterResume)
	}
}

func TestAgentToolConcurrentDuplicateAdvanceHasSingleSideEffect(t *testing.T) {
	ctx := context.Background()
	specs := toolTestSpecs(toolTestEchoTool)
	provider := &toolTestProvider{specs: specs}
	env := newToolTestEnv(t, "run_duplicate", provider, frozenToolsFromSpecs(specs))
	runner := newToolTestRunner(t, env, nil)
	if _, err := runner.ToolBatch(ctx, env.batchInput("batch_duplicate", "ms_1", testToolCall("c1", toolTestEchoTool, "once"))); err != nil {
		t.Fatalf("ToolBatch: %v", err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]workerhttp.ToolAdvanceResult, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = runner.ToolAdvance(ctx, env.advanceInput("batch_duplicate", 0))
		}(i)
	}
	close(start)
	wg.Wait()
	// Either the loser replays the stored result or it observes "changed
	// concurrently" while the winner saves; what is forbidden is a second
	// side effect. A follow-up advance must always converge to complete.
	provider.mu.Lock()
	calls := len(provider.calls)
	provider.mu.Unlock()
	if calls != 1 {
		t.Fatalf("provider calls under duplicate advance = %d, want 1 (errs=%v results=%+v)", calls, errs, results)
	}
	final, err := runner.ToolAdvance(ctx, env.advanceInput("batch_duplicate", 0))
	if err != nil || final.Status != "complete" || final.NextIndex != 1 || len(final.Results) != 1 ||
		final.Results[0].Status != "ok" || final.Results[0].Content[0].Text != "echo:once" {
		t.Fatalf("follow-up advance = %+v err=%v", final, err)
	}
	provider.mu.Lock()
	calls = len(provider.calls)
	provider.mu.Unlock()
	if calls != 1 {
		t.Fatalf("follow-up advance repeated the side effect: calls=%d", calls)
	}
}

func installReceiptCompletionFailure(t *testing.T, env *toolTestEnv, callID string) {
	t.Helper()
	_, err := env.db.ExecContext(env.ctx, `CREATE TRIGGER fail_receipt_complete BEFORE UPDATE ON agent_receipts
 WHEN OLD.status='intent' AND NEW.status='succeeded' AND NEW.call_id='`+callID+`'
 BEGIN SELECT RAISE(ABORT, 'forced receipt completion failure'); END`)
	if err != nil {
		t.Fatalf("install receipt failure trigger: %v", err)
	}
}

func dropReceiptCompletionFailure(t *testing.T, env *toolTestEnv) {
	t.Helper()
	if _, err := env.db.ExecContext(env.ctx, `DROP TRIGGER fail_receipt_complete`); err != nil {
		t.Fatalf("drop receipt failure trigger: %v", err)
	}
}

func pendingEffectBatch(t *testing.T, ctx context.Context, env *toolTestEnv, runner *agentToolRunner, batchID, callID string) workerhttp.ToolBatchResult {
	t.Helper()
	res, err := runner.ToolBatch(ctx, env.batchInput(batchID, "ms_1", testToolCall(callID, toolTestEffectWrite, "first")))
	if err != nil || len(res.Decisions) != 1 || res.Decisions[0].Status != "pending_approval" || res.Decisions[0].ApprovalID == "" {
		t.Fatalf("effect ToolBatch = %+v err=%v", res, err)
	}
	pending, err := runner.ToolAdvance(ctx, env.advanceInput(batchID, 0))
	if err != nil || pending.Status != "pending_approval" || pending.NextIndex != 0 {
		t.Fatalf("effect batch did not wait for approval = %+v err=%v", pending, err)
	}
	if _, err := env.st.DecideApproval(ctx, toolTestOwner, res.Decisions[0].ApprovalID, "approve", "approve-"+batchID); err != nil {
		t.Fatalf("approve %s: %v", batchID, err)
	}
	return res
}

func TestAgentToolReceiptRecoveryAfterBusinessSuccess(t *testing.T) {
	ctx := context.Background()
	specs := toolTestSpecs(toolTestEffectWrite)

	t.Run("idempotent provider reconciles a completed side effect after receipt completion failure", func(t *testing.T) {
		provider := newEffectProvider(specs, true)
		env := newToolTestEnv(t, "run_recover", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		pendingEffectBatch(t, ctx, env, runner, "batch_recover", "call_recover")
		opKey := operationKeyFor(env.runID, "batch_recover", "call_recover", toolTestEffectWrite, 1)
		installReceiptCompletionFailure(t, env, "call_recover")

		// Business success happens, then the receipt completion fails. The
		// response is partial/unknown, the call stays unfinished and the receipt
		// stays at intent: no final tool error is persisted that would block
		// reconciliation.
		partial, err := runner.ToolAdvance(ctx, env.advanceInput("batch_recover", 0))
		if err != nil || partial.Status != "partial" || partial.NextIndex != 0 || len(partial.Results) != 1 ||
			partial.Results[0].Status != "error" || partial.Results[0].Error == nil ||
			!strings.Contains(partial.Results[0].Error.Message, "receipt could not be completed") {
			t.Fatalf("advance with receipt completion failure = %+v err=%v", partial, err)
		}
		provider.mu.Lock()
		sideEffects, invokes := provider.sideEffects, provider.invokes[opKey]
		provider.mu.Unlock()
		if sideEffects != 1 || invokes != 1 {
			t.Fatalf("after receipt failure sideEffects=%d invokes=%d, want 1/1", sideEffects, invokes)
		}
		receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
		if err != nil || receipt.Status != "intent" || receipt.CallID != "call_recover" {
			t.Fatalf("receipt after completion failure = %+v err=%v, want intent", receipt, err)
		}
		rawState, ok, err := env.st.GetToolBatch(ctx, toolTestOwner, env.runID, "batch_recover")
		if err != nil || !ok {
			t.Fatalf("GetToolBatch: ok=%v err=%v", ok, err)
		}
		var state toolBatchState
		if err := json.Unmarshal(rawState, &state); err != nil || len(state.Calls) != 1 {
			t.Fatalf("batch state = %s err=%v", rawState, err)
		}
		if state.Calls[0].Done || state.Calls[0].Result != nil {
			t.Fatalf("receipt completion failure was persisted as a final call result: %+v", state.Calls[0])
		}

		dropReceiptCompletionFailure(t, env)
		// Retry while the approval is still valid: the committed result is
		// reconciled and never re-dispatched as a second side effect.
		restarted := newToolTestRunner(t, env, nil)
		recovered, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_recover", 0))
		if err != nil || recovered.Status != "complete" || recovered.NextIndex != 1 || len(recovered.Results) != 1 ||
			recovered.Results[0].Status != "ok" || len(recovered.Results[0].Content) != 1 ||
			recovered.Results[0].Content[0].Text != "effect:first" {
			t.Fatalf("reconciled advance = %+v err=%v", recovered, err)
		}
		provider.mu.Lock()
		sideEffects, invokes, reconciles := provider.sideEffects, provider.invokes[opKey], provider.reconcileCalls
		provider.mu.Unlock()
		if sideEffects != 1 {
			t.Fatalf("reconciliation repeated the side effect: sideEffects=%d", sideEffects)
		}
		if invokes != 2 || reconciles != 1 {
			t.Fatalf("reconciliation invokes=%d reconciles=%d, want idempotent re-invocation 2/1", invokes, reconciles)
		}
		receipt, err = env.st.GetReceipt(ctx, toolTestOwner, opKey)
		if err != nil || receipt.Status != "succeeded" || receipt.ResultJSON == "" {
			t.Fatalf("receipt after reconciliation = %+v err=%v, want succeeded", receipt, err)
		}
		if pendingReceipts, err := env.st.ListPendingReceipts(ctx, toolTestOwner, env.runID); err != nil || len(pendingReceipts) != 0 {
			t.Fatalf("pending receipts after reconciliation = %+v err=%v", pendingReceipts, err)
		}
		// Once the batch marked the call done, replay never touches the provider
		// or the reconciler again, even after the approval expires: a terminal
		// receipt is authoritative.
		env.clock.Advance(31 * time.Minute)
		replay, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_recover", 0))
		if err != nil || replay.Status != "complete" || replay.NextIndex != 1 || replay.Results[0].Content[0].Text != "effect:first" {
			t.Fatalf("reconciled replay = %+v err=%v", replay, err)
		}
		provider.mu.Lock()
		sideEffects, invokes, reconciles = provider.sideEffects, provider.invokes[opKey], provider.reconcileCalls
		provider.mu.Unlock()
		if sideEffects != 1 || invokes != 2 || reconciles != 1 {
			t.Fatalf("replay changed counts: sideEffects=%d invokes=%d reconciles=%d", sideEffects, invokes, reconciles)
		}
	})

	t.Run("revoked or expired approval stops an intent unknown without re-invoking", func(t *testing.T) {
		for _, expire := range []bool{false, true} {
			name := "revoked"
			if expire {
				name = "expired"
			}
			provider := newEffectProvider(specs, true)
			env := newToolTestEnv(t, "run_intent_"+name, provider, frozenToolsFromSpecs(specs))
			runner := newToolTestRunner(t, env, nil)
			batchID := "batch_intent_" + name
			callID := "call_intent_" + name
			res := pendingEffectBatch(t, ctx, env, runner, batchID, callID)
			opKey := operationKeyFor(env.runID, batchID, callID, toolTestEffectWrite, 1)
			installReceiptCompletionFailure(t, env, callID)
			partial, err := runner.ToolAdvance(ctx, env.advanceInput(batchID, 0))
			if err != nil || partial.Status != "partial" || partial.NextIndex != 0 || len(partial.Results) != 1 ||
				partial.Results[0].Status != "error" || !strings.Contains(partial.Results[0].Error.Message, "receipt could not be completed") {
				t.Fatalf("%s first advance = %+v err=%v", name, partial, err)
			}
			dropReceiptCompletionFailure(t, env)
			if expire {
				env.clock.Advance(31 * time.Minute)
			} else if _, err := env.db.ExecContext(ctx, `UPDATE agent_approvals SET status='revoked' WHERE id=?`, res.Decisions[0].ApprovalID); err != nil {
				t.Fatalf("%s revoke: %v", name, err)
			}
			restarted := newToolTestRunner(t, env, nil)
			adv, err := restarted.ToolAdvance(ctx, env.advanceInput(batchID, 0))
			if err != nil || adv.Status != "partial" || adv.NextIndex != 0 || len(adv.Results) != 1 ||
				adv.Results[0].Status != "error" || adv.Results[0].Error == nil ||
				!strings.Contains(adv.Results[0].Error.Message, "outcome is unknown") {
				t.Fatalf("%s advance with invalid approval = %+v err=%v", name, adv, err)
			}
			provider.mu.Lock()
			sideEffects, invokes, reconciles := provider.sideEffects, provider.invokes[opKey], provider.reconcileCalls
			provider.mu.Unlock()
			if sideEffects != 1 || invokes != 1 || reconciles != 0 {
				t.Fatalf("%s counts sideEffects=%d invokes=%d reconciles=%d, want 1/1/0 (no re-invocation)", name, sideEffects, invokes, reconciles)
			}
			receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
			if err != nil || receipt.Status != "intent" || receipt.ResultJSON != "" {
				t.Fatalf("%s receipt = %+v err=%v, want untouched intent", name, receipt, err)
			}
			rawState, ok, err := env.st.GetToolBatch(ctx, toolTestOwner, env.runID, batchID)
			if err != nil || !ok {
				t.Fatalf("%s GetToolBatch: ok=%v err=%v", name, ok, err)
			}
			var state toolBatchState
			if err := json.Unmarshal(rawState, &state); err != nil || len(state.Calls) != 1 || state.Calls[0].Done {
				t.Fatalf("%s batch state = %s err=%v", name, rawState, err)
			}
		}
	})

	t.Run("lookup reconciliation retrieves the same result without re-invoking", func(t *testing.T) {
		provider := newEffectProvider(specs, true)
		provider.reconcileMode = "lookup"
		env := newToolTestEnv(t, "run_lookup", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		pendingEffectBatch(t, ctx, env, runner, "batch_lookup", "call_lookup")
		opKey := operationKeyFor(env.runID, "batch_lookup", "call_lookup", toolTestEffectWrite, 1)
		// Simulate the crash gap: the receipt intent exists, the domain side
		// effect committed, but neither the receipt result nor the batch state
		// recorded it.
		if _, created, err := env.st.BeginReceipt(ctx, store.Receipt{
			OperationKey: opKey, OwnerUserID: toolTestOwner, RunID: env.runID, CallID: "call_lookup",
			ToolName: toolTestEffectWrite, ToolVersion: 1, RequestDigest: argsDigest([]byte(`{"text":"first"}`)), IntentJSON: `{}`,
		}); err != nil || !created {
			t.Fatalf("seed intent receipt: created=%v err=%v", created, err)
		}
		provider.mu.Lock()
		provider.committed[opKey] = toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: "effect:first"}}}
		provider.sideEffects = 1
		provider.mu.Unlock()

		recovered, err := runner.ToolAdvance(ctx, env.advanceInput("batch_lookup", 0))
		if err != nil || recovered.Status != "complete" || recovered.NextIndex != 1 || len(recovered.Results) != 1 ||
			recovered.Results[0].Status != "ok" || recovered.Results[0].Content[0].Text != "effect:first" {
			t.Fatalf("lookup reconciliation = %+v err=%v", recovered, err)
		}
		provider.mu.Lock()
		sideEffects, invokes, reconciles := provider.sideEffects, provider.invokes[opKey], provider.reconcileCalls
		provider.mu.Unlock()
		if sideEffects != 1 || invokes != 0 || reconciles != 1 {
			t.Fatalf("lookup counts sideEffects=%d invokes=%d reconciles=%d, want 1/0/1", sideEffects, invokes, reconciles)
		}
		receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
		if err != nil || receipt.Status != "succeeded" {
			t.Fatalf("receipt after lookup = %+v err=%v", receipt, err)
		}
	})

	t.Run("non-reconcilable provider stays stopped without re-dispatch or false success", func(t *testing.T) {
		inner := newEffectProvider(specs, true)
		provider := &plainEffectProvider{inner: inner}
		env := newToolTestEnv(t, "run_plain", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		pendingEffectBatch(t, ctx, env, runner, "batch_plain", "call_plain")
		opKey := operationKeyFor(env.runID, "batch_plain", "call_plain", toolTestEffectWrite, 1)
		installReceiptCompletionFailure(t, env, "call_plain")
		partial, err := runner.ToolAdvance(ctx, env.advanceInput("batch_plain", 0))
		if err != nil || partial.Status != "partial" || partial.NextIndex != 0 {
			t.Fatalf("first advance = %+v err=%v", partial, err)
		}
		dropReceiptCompletionFailure(t, env)
		for attempt := 0; attempt < 2; attempt++ {
			restarted := newToolTestRunner(t, env, nil)
			adv, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_plain", 0))
			if err != nil || adv.Status != "partial" || adv.NextIndex != 0 || len(adv.Results) != 1 ||
				adv.Results[0].Status != "error" || adv.Results[0].Error == nil ||
				!strings.Contains(adv.Results[0].Error.Message, "outcome is unknown") {
				t.Fatalf("unknown attempt %d = %+v err=%v", attempt, adv, err)
			}
		}
		inner.mu.Lock()
		sideEffects, invokes := inner.sideEffects, inner.invokes[opKey]
		inner.mu.Unlock()
		if sideEffects != 1 || invokes != 1 {
			t.Fatalf("non-reconcilable provider was re-dispatched: sideEffects=%d invokes=%d, want 1/1", sideEffects, invokes)
		}
		receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
		if err != nil || receipt.Status != "intent" || receipt.ResultJSON != "" {
			t.Fatalf("receipt after unknown stops = %+v err=%v, want untouched intent", receipt, err)
		}
		if pending, err := env.st.ListPendingReceipts(ctx, toolTestOwner, env.runID); err != nil || len(pending) != 1 {
			t.Fatalf("pending receipts = %+v err=%v, want 1", pending, err)
		}
		rawState, ok, err := env.st.GetToolBatch(ctx, toolTestOwner, env.runID, "batch_plain")
		if err != nil || !ok {
			t.Fatalf("GetToolBatch: ok=%v err=%v", ok, err)
		}
		var state toolBatchState
		if err := json.Unmarshal(rawState, &state); err != nil || len(state.Calls) != 1 || state.Calls[0].Done {
			t.Fatalf("batch state after unknown stops = %s err=%v", rawState, err)
		}
	})

	t.Run("reconciler that cannot confirm leaves the intent unknown", func(t *testing.T) {
		for _, mode := range []string{"not_found", "error"} {
			provider := newEffectProvider(specs, true)
			provider.reconcileMode = mode
			env := newToolTestEnv(t, "run_unconfirmed_"+mode, provider, frozenToolsFromSpecs(specs))
			runner := newToolTestRunner(t, env, nil)
			pendingEffectBatch(t, ctx, env, runner, "batch_unconfirmed_"+mode, "call_unconfirmed")
			opKey := operationKeyFor(env.runID, "batch_unconfirmed_"+mode, "call_unconfirmed", toolTestEffectWrite, 1)
			installReceiptCompletionFailure(t, env, "call_unconfirmed")
			if _, err := runner.ToolAdvance(ctx, env.advanceInput("batch_unconfirmed_"+mode, 0)); err != nil {
				t.Fatalf("%s first advance: %v", mode, err)
			}
			dropReceiptCompletionFailure(t, env)
			restarted := newToolTestRunner(t, env, nil)
			adv, err := restarted.ToolAdvance(ctx, env.advanceInput("batch_unconfirmed_"+mode, 0))
			if err != nil || adv.Status != "partial" || adv.NextIndex != 0 || len(adv.Results) != 1 ||
				adv.Results[0].Status != "error" || adv.Results[0].Error == nil ||
				!strings.Contains(adv.Results[0].Error.Message, "outcome is unknown") {
				t.Fatalf("%s unconfirmed advance = %+v err=%v", mode, adv, err)
			}
			provider.mu.Lock()
			sideEffects, invokes, reconciles := provider.sideEffects, provider.invokes[opKey], provider.reconcileCalls
			provider.mu.Unlock()
			if sideEffects != 1 || invokes != 1 || reconciles != 1 {
				t.Fatalf("%s counts sideEffects=%d invokes=%d reconciles=%d, want 1/1/1", mode, sideEffects, invokes, reconciles)
			}
			receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
			if err != nil || receipt.Status != "intent" {
				t.Fatalf("%s receipt = %+v err=%v, want intent", mode, receipt, err)
			}
		}
	})

	t.Run("provider failure is recorded as a failed receipt and replayed without re-invocation", func(t *testing.T) {
		provider := newEffectProvider(specs, true)
		provider.failInvoke = &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "upstream down", Retryable: true}
		env := newToolTestEnv(t, "run_provider_fail", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		pendingEffectBatch(t, ctx, env, runner, "batch_provider_fail", "call_provider_fail")
		opKey := operationKeyFor(env.runID, "batch_provider_fail", "call_provider_fail", toolTestEffectWrite, 1)
		adv, err := runner.ToolAdvance(ctx, env.advanceInput("batch_provider_fail", 0))
		if err != nil || adv.Status != "complete" || adv.NextIndex != 1 || len(adv.Results) != 1 ||
			adv.Results[0].Status != "error" || adv.Results[0].Error == nil ||
			adv.Results[0].Error.Class != "unavailable" || !adv.Results[0].Error.Retryable {
			t.Fatalf("provider failure advance = %+v err=%v", adv, err)
		}
		provider.mu.Lock()
		sideEffects, invokes := provider.sideEffects, provider.invokes[opKey]
		provider.mu.Unlock()
		if sideEffects != 0 || invokes != 1 {
			t.Fatalf("provider failure counts sideEffects=%d invokes=%d, want 0/1", sideEffects, invokes)
		}
		receipt, err := env.st.GetReceipt(ctx, toolTestOwner, opKey)
		if err != nil || receipt.Status != "failed" || receipt.ResultJSON == "" {
			t.Fatalf("failed receipt = %+v err=%v", receipt, err)
		}
		// Replay returns the recorded failure; it is a terminal receipt, never
		// re-dispatched or upgraded to success.
		replay, err := newToolTestRunner(t, env, nil).ToolAdvance(ctx, env.advanceInput("batch_provider_fail", 0))
		if err != nil || replay.Status != "complete" || len(replay.Results) != 1 || replay.Results[0].Status != "error" ||
			replay.Results[0].Error.Class != "unavailable" {
			t.Fatalf("failed receipt replay = %+v err=%v", replay, err)
		}
		provider.mu.Lock()
		invokes = provider.invokes[opKey]
		provider.mu.Unlock()
		if invokes != 1 {
			t.Fatalf("failed receipt replay invoked provider: invokes=%d", invokes)
		}
	})
}

func TestAgentToolApprovalBindingMismatchAndTamperedArgsAreDenied(t *testing.T) {
	ctx := context.Background()
	specs := toolTestSpecs(toolTestPaidTool)
	approveOne := func(t *testing.T, env *toolTestEnv, runner *agentToolRunner, batchID, callID, text string) workerhttp.ToolBatchResult {
		t.Helper()
		res, err := runner.ToolBatch(ctx, env.batchInput(batchID, "ms_1", testToolCall(callID, toolTestPaidTool, text)))
		if err != nil || len(res.Decisions) != 1 || res.Decisions[0].Status != "pending_approval" || res.Decisions[0].ApprovalID == "" {
			t.Fatalf("%s ToolBatch = %+v err=%v", batchID, res, err)
		}
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, res.Decisions[0].ApprovalID, "approve", "approve-"+batchID); err != nil {
			t.Fatalf("%s approve: %v", batchID, err)
		}
		return res
	}
	assertDeniedNoCall := func(t *testing.T, env *toolTestEnv, runner *agentToolRunner, provider *toolTestProvider, batchID, callID string) {
		t.Helper()
		adv, err := runner.ToolAdvance(ctx, env.advanceInput(batchID, 0))
		if err != nil || adv.Status != "denied" || adv.NextIndex != 1 || len(adv.Results) != 1 ||
			adv.Results[0].Status != "denied" || adv.Results[0].Error == nil ||
			!strings.Contains(adv.Results[0].Error.Message, "binding no longer matches") {
			t.Fatalf("%s tampered advance = %+v err=%v", batchID, adv, err)
		}
		provider.mu.Lock()
		calls := append([]string(nil), provider.calls...)
		provider.mu.Unlock()
		if len(calls) != 0 {
			t.Fatalf("%s tampered advance executed provider: %v", batchID, calls)
		}
	}

	t.Run("changed approval target is rejected even with a stale binding digest", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_bind_target", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		res := approveOne(t, env, runner, "batch_bind_target", "c_target", "paid")
		if _, err := env.db.ExecContext(ctx, `UPDATE agent_approvals SET target_id='other_target' WHERE id=?`, res.Decisions[0].ApprovalID); err != nil {
			t.Fatal(err)
		}
		assertDeniedNoCall(t, env, runner, provider, "batch_bind_target", "c_target")
	})

	t.Run("changed approval call digest or binding digest is rejected", func(t *testing.T) {
		for name, update := range map[string]string{
			"call_digest":    `UPDATE agent_approvals SET call_digest='changed-call-digest' WHERE id=?`,
			"binding_digest": `UPDATE agent_approvals SET binding_digest='changed-binding-digest' WHERE id=?`,
		} {
			provider := &toolTestProvider{specs: specs}
			env := newToolTestEnv(t, "run_bind_"+name, provider, frozenToolsFromSpecs(specs))
			runner := newToolTestRunner(t, env, nil)
			res := approveOne(t, env, runner, "batch_bind_"+name, "c_"+name, "paid")
			if _, err := env.db.ExecContext(ctx, update, res.Decisions[0].ApprovalID); err != nil {
				t.Fatal(err)
			}
			assertDeniedNoCall(t, env, runner, provider, "batch_bind_"+name, "c_"+name)
		}
	})

	t.Run("changed frozen snapshot target invalidates the earlier approval", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_bind_snapshot", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		approveOne(t, env, runner, "batch_bind_snapshot", "c_snapshot", "paid")
		raw, err := json.Marshal(map[string]any{
			"run_id": env.runID, "owner_user_id": toolTestOwner, "definition_id": toolTestDefinition, "definition_version": 1,
			"scope": map[string]any{"type": toolTestTargetKind, "id": "work_2"}, "tools": frozenToolsFromSpecs(specs),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := env.st.SaveRunSnapshot(ctx, toolTestOwner, env.runID, string(raw)); err != nil {
			t.Fatal(err)
		}
		assertDeniedNoCall(t, env, runner, provider, "batch_bind_snapshot", "c_snapshot")
	})

	t.Run("args changed in the persisted batch after approval are rejected", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_bind_batch_args", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		approveOne(t, env, runner, "batch_bind_batch_args", "c_batch_args", "paid")
		result, err := env.db.ExecContext(ctx, `UPDATE agent_run_events
 SET payload_json = replace(payload_json, '"args":{"text":"paid"}', '"args":{"text":"evil"}')
 WHERE run_id=? AND kind='tool_batch'`, env.runID)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := result.RowsAffected(); n != 1 {
			t.Fatalf("tampered batch event rows = %d, want 1", n)
		}
		assertDeniedNoCall(t, env, runner, provider, "batch_bind_batch_args", "c_batch_args")
	})

	t.Run("approval from another call cannot authorize this call", func(t *testing.T) {
		provider := &toolTestProvider{specs: specs}
		env := newToolTestEnv(t, "run_bind_cross", provider, frozenToolsFromSpecs(specs))
		runner := newToolTestRunner(t, env, nil)
		resA, err := runner.ToolBatch(ctx, env.batchInput("batch_cross_a", "ms_1", testToolCall("c_cross_a", toolTestPaidTool, "a")))
		if err != nil || resA.Decisions[0].Status != "pending_approval" {
			t.Fatalf("batch A = %+v %v", resA, err)
		}
		resB, err := runner.ToolBatch(ctx, env.batchInput("batch_cross_b", "ms_1", testToolCall("c_cross_b", toolTestPaidTool, "b")))
		if err != nil || resB.Decisions[0].Status != "pending_approval" {
			t.Fatalf("batch B = %+v %v", resB, err)
		}
		if _, err := env.st.DecideApproval(ctx, toolTestOwner, resB.Decisions[0].ApprovalID, "approve", "approve-cross-b"); err != nil {
			t.Fatal(err)
		}
		// Point A's persisted call state at B's approved approval id.
		result, err := env.db.ExecContext(ctx, `UPDATE agent_run_events SET payload_json = replace(payload_json, ?, ?)
 WHERE run_id=? AND kind='tool_batch' AND payload_json LIKE ?`,
			resA.Decisions[0].ApprovalID, resB.Decisions[0].ApprovalID, env.runID, "%batch_cross_a%")
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := result.RowsAffected(); n != 1 {
			t.Fatalf("cross-approval tamper rows = %d, want 1", n)
		}
		assertDeniedNoCall(t, env, runner, provider, "batch_cross_a", "c_cross_a")
	})
}

// critiqueToolStub records the idempotency key the Critique agent provider
// passes into the review service. It lets the assembly tests verify the
// provider's stable-key fallback and reconciliation path without a database.
type critiqueToolStub struct {
	mu      sync.Mutex
	starts  int
	lastKey string
	ops     []string
}

func (s *critiqueToolStub) note(op, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops = append(s.ops, op)
	if key != "" {
		s.lastKey = key
	}
}

func (s *critiqueToolStub) GetReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	s.note("get", "")
	return critiqueapi.ReviewView{Review: critiqueapi.ReviewJob{ID: "job-1"}}, nil
}

func (s *critiqueToolStub) StartReview(_ context.Context, _ critiqueapi.Caller, req critiqueapi.StartReviewRequest) (critiqueapi.ReviewView, error) {
	s.mu.Lock()
	s.starts++
	s.ops = append(s.ops, "start")
	s.lastKey = req.IdempotencyKey
	s.mu.Unlock()
	return critiqueapi.ReviewView{Review: critiqueapi.ReviewJob{ID: "job-1"}}, nil
}

func (s *critiqueToolStub) CancelReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	s.note("cancel", "")
	return critiqueapi.ReviewView{Review: critiqueapi.ReviewJob{ID: "job-1"}}, nil
}

func (s *critiqueToolStub) RetryReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	s.note("retry", "")
	return critiqueapi.ReviewView{Review: critiqueapi.ReviewJob{ID: "job-1"}}, nil
}

func (s *critiqueToolStub) Rereview(_ context.Context, _ critiqueapi.Caller, _ string, idempotencyKey string) (critiqueapi.ReviewView, error) {
	s.note("rereview", idempotencyKey)
	return critiqueapi.ReviewView{Review: critiqueapi.ReviewJob{ID: "job-2"}}, nil
}

func (s *critiqueToolStub) ListReviews(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReviewJob, error) {
	return nil, nil
}

func (s *critiqueToolStub) GetReport(context.Context, critiqueapi.Caller, string) (critiqueapi.ReportView, error) {
	return critiqueapi.ReportView{}, nil
}

func (s *critiqueToolStub) ListReports(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReportView, error) {
	return nil, nil
}

func TestCritiqueAgentProviderUsesStableIdempotencyKeyAndReconciles(t *testing.T) {
	ctx := context.Background()
	svc := &critiqueToolStub{}
	provider, err := critiqueagent.New(svc)
	if err != nil {
		t.Fatalf("critiqueagent.New: %v", err)
	}
	startCall := toolapi.Call{Name: critiqueagent.ToolReviewStart, Caller: toolapi.PrincipalView{UserID: "alice"},
		Args: json.RawMessage(`{"scope_id":"asset-1","object_id":"asset-1"}`), IdemKey: "op_stable_start"}
	if _, err := provider.Invoke(ctx, startCall); err != nil {
		t.Fatalf("Invoke start with stable key: %v", err)
	}
	svc.mu.Lock()
	key, starts := svc.lastKey, svc.starts
	svc.mu.Unlock()
	if key != "op_stable_start" || starts != 1 {
		t.Fatalf("start idempotency key = %q starts=%d, want stable Call.IdemKey fallback", key, starts)
	}
	// Reconcile re-invokes the idempotent review start with the same key and
	// reports the committed result as confirmed.
	result, confirmed, err := provider.Reconcile(ctx, startCall)
	if err != nil || !confirmed || len(result.Content) != 1 {
		t.Fatalf("Reconcile start = %+v confirmed=%v err=%v", result, confirmed, err)
	}
	svc.mu.Lock()
	key, starts = svc.lastKey, svc.starts
	svc.mu.Unlock()
	if key != "op_stable_start" || starts != 2 {
		t.Fatalf("reconcile key = %q starts=%d, want the same stable key re-invoked", key, starts)
	}
	// An explicit model idempotency key still wins over the fallback.
	explicitCall := startCall
	explicitCall.Args = json.RawMessage(`{"scope_id":"asset-1","object_id":"asset-1","idempotency_key":"model-key"}`)
	if _, err := provider.Invoke(ctx, explicitCall); err != nil {
		t.Fatalf("Invoke start with explicit key: %v", err)
	}
	svc.mu.Lock()
	key = svc.lastKey
	svc.mu.Unlock()
	if key != "model-key" {
		t.Fatalf("explicit idempotency key = %q, want model-key", key)
	}
	// Rereview uses the same stable-key fallback and is reconcilable.
	rereviewCall := toolapi.Call{Name: critiqueagent.ToolReviewRereview, Caller: toolapi.PrincipalView{UserID: "alice"},
		Args: json.RawMessage(`{"report_id":"rep-1"}`), IdemKey: "op_stable_rereview"}
	if _, err := provider.Invoke(ctx, rereviewCall); err != nil {
		t.Fatalf("Invoke rereview: %v", err)
	}
	svc.mu.Lock()
	key = svc.lastKey
	svc.mu.Unlock()
	if key != "op_stable_rereview" {
		t.Fatalf("rereview idempotency key = %q, want stable fallback", key)
	}
	if _, confirmed, err := provider.Reconcile(ctx, rereviewCall); err != nil || !confirmed {
		t.Fatalf("Reconcile rereview confirmed=%v err=%v", confirmed, err)
	}
	// State tools are not backed by a stable-key idempotency; they must not be
	// reconciled (so an unknown intent for them stays stopped).
	for _, name := range []toolapi.Name{critiqueagent.ToolReviewCancel, critiqueagent.ToolReviewRetry} {
		call := toolapi.Call{Name: name, Caller: toolapi.PrincipalView{UserID: "alice"}, Args: json.RawMessage(`{"review_id":"job-1"}`), IdemKey: "op_state"}
		if _, confirmed, err := provider.Reconcile(ctx, call); err != nil || confirmed {
			t.Fatalf("Reconcile %s confirmed=%v err=%v, want unconfirmed", name, confirmed, err)
		}
	}
	// Reconcile without any stable key refuses to re-invoke.
	noKey := startCall
	noKey.IdemKey = ""
	if _, confirmed, err := provider.Reconcile(ctx, noKey); err != nil || confirmed {
		t.Fatalf("Reconcile without stable key confirmed=%v err=%v, want unconfirmed", confirmed, err)
	}
}
