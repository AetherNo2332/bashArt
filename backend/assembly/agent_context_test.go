package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func contextTestNow() time.Time {
	return time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
}

// contextTestProvider is a scripted read-only provider: it records the Turn it
// received and returns the configured fragments or error.
type contextTestProvider struct {
	name        string
	requirement agentcontextapi.Requirement
	fetch       func(turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error)
	fragments   []agentcontextapi.Fragment
	err         error

	mu      sync.Mutex
	calls   int
	turns   []agentcontextapi.Turn
	current []agentcontextapi.Fragment
}

func (p *contextTestProvider) Name() string { return p.name }
func (p *contextTestProvider) Requirement() agentcontextapi.Requirement {
	return p.requirement
}
func (p *contextTestProvider) Fetch(_ context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.turns = append(p.turns, turn)
	if p.fetch != nil {
		return p.fetch(turn)
	}
	return append([]agentcontextapi.Fragment(nil), p.fragments...), p.err
}
func (p *contextTestProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}
func (p *contextTestProvider) seenTurns() []agentcontextapi.Turn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]agentcontextapi.Turn(nil), p.turns...)
}

// contextTestInner records the decorated request that reaches the real
// model-step port and never calls an upstream.
type contextTestInner struct {
	output workerhttp.ModelStepOutput
	err    error

	mu     sync.Mutex
	calls  int
	inputs []workerhttp.ModelStepInput
}

func (i *contextTestInner) ModelStep(_ context.Context, in workerhttp.ModelStepInput) (workerhttp.ModelStepOutput, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.calls++
	i.inputs = append(i.inputs, in)
	if i.err != nil {
		return workerhttp.ModelStepOutput{}, i.err
	}
	out := i.output
	if out.StepID == "" {
		out.StepID = in.StepID
	}
	if out.StopReason == "" {
		out.StopReason = "stop"
	}
	return out, nil
}

func (i *contextTestInner) snapshot() (int, []workerhttp.ModelStepInput) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.calls, append([]workerhttp.ModelStepInput(nil), i.inputs...)
}

func newContextTestStore(t *testing.T) *store.S {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-context.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrations.ApplyDialect: %v", err)
	}
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: contextTestNow,
		NewID:     func() (string, error) { return "id_fixed", nil },
		OwnerGate: agentUnitOwnerGate{}, RunOccupancy: agentUnitOccupancy{},
	})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return st
}

func seedContextTestRun(t *testing.T, st *store.S, owner, runID, sessionID, scopeType, scopeID string, selections []map[string]string) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateRun(ctx, store.Run{
		ID: runID, SessionID: sessionID, UserID: owner, ScopeType: scopeType, ScopeID: scopeID,
		DefinitionID: DefaultAgentDefinitionID, DefinitionVersion: DefaultAgentDefinitionVersion,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	input := map[string]any{"text": "hello"}
	if len(selections) > 0 {
		input["selections"] = selections
	}
	snapshot := map[string]any{
		"run_id": runID, "session_id": sessionID, "owner_user_id": owner,
		"scope": map[string]any{"type": scopeType, "id": scopeID},
		"input": input,
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRunSnapshot(ctx, owner, runID, string(raw)); err != nil {
		t.Fatalf("SaveRunSnapshot: %v", err)
	}
}

func contextTestRequest(t *testing.T, requestJSON []byte) map[string]json.RawMessage {
	t.Helper()
	var request map[string]json.RawMessage
	if err := json.Unmarshal(requestJSON, &request); err != nil || request == nil {
		t.Fatalf("decorated request is not a JSON object: %v (%s)", err, requestJSON)
	}
	return request
}

func contextTestSystem(t *testing.T, requestJSON []byte) string {
	t.Helper()
	raw, ok := contextTestRequest(t, requestJSON)["system"]
	if !ok {
		return ""
	}
	var system string
	if err := json.Unmarshal(raw, &system); err != nil {
		t.Fatalf("system field is not a string: %v", err)
	}
	return system
}

func contextTestFrameCode(t *testing.T, err error) string {
	t.Helper()
	var frame *workerhttp.FrameError
	if !errors.As(err, &frame) {
		t.Fatalf("error is not a worker FrameError: %v", err)
	}
	return frame.Code
}

func TestAgentContextStepInjectsOrderedFragmentsAndPreservesRequest(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_1", "sess_ctx_1", "asset", "asset_1",
		[]map[string]string{{"id": "sel_1", "kind": "asset", "ref": "asset_1"}})
	critique := &contextTestProvider{name: "critique.report.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "critique.report.rep_1", Key: "critique.report:rep_1", Title: "Critique 批改报告 v1", Text: "report-context-body", Tokens: 21},
	}}
	drama := &contextTestProvider{name: "drama.episode.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "drama.episode.ep_1", Key: "drama.episode:ep_1", Title: "短剧分集 第1集 标题", Text: "drama-context-body", Tokens: 19},
	}}
	inner := &contextTestInner{output: workerhttp.ModelStepOutput{Text: "answer"}}
	// Fragments omit Provider so the runner (not the decorator) attributes it.
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{critique, drama}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"system":"base-system","tools":["critique.report.read"],"resolved_tools":[{"name":"critique.report.read","input_schema":{"type":"object"}}],"max_output_tokens":64}`)
	out, err := stepRunner.ModelStep(context.Background(), workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_1", StepID: "ms_1", StepIndex: 3,
		ModelID: "text-model", MaxOutputTokens: 64, RequestJSON: base,
	})
	if err != nil {
		t.Fatalf("ModelStep: %v", err)
	}
	if out.StepID != "ms_1" || out.Text != "answer" {
		t.Fatalf("delegated output = %+v", out)
	}
	calls, inputs := inner.snapshot()
	if calls != 1 || len(inputs) != 1 {
		t.Fatalf("inner calls = %d, want 1", calls)
	}
	delegated := inputs[0]
	if delegated.WorkerID != "worker-1" || delegated.OwnerUserID != "alice" || delegated.RunID != "run_ctx_1" ||
		delegated.StepID != "ms_1" || delegated.StepIndex != 3 || delegated.ModelID != "text-model" || delegated.MaxOutputTokens != 64 {
		t.Fatalf("delegated input changed: %+v", delegated)
	}
	system := contextTestSystem(t, delegated.RequestJSON)
	if !strings.HasPrefix(system, "base-system\n\n"+agentContextBlockOpen) {
		t.Fatalf("system did not keep base prompt and append context block: %q", system)
	}
	if !strings.Contains(system, "report-context-body") || !strings.Contains(system, "drama-context-body") ||
		!strings.Contains(system, "Critique 批改报告 v1") || !strings.Contains(system, "短剧分集 第1集 标题") {
		t.Fatalf("system is missing provider fragments: %q", system)
	}
	if strings.Index(system, "report-context-body") > strings.Index(system, "drama-context-body") {
		t.Fatalf("fragments are not in declared provider order: %q", system)
	}
	// Every non-system canonical field survived byte-for-byte.
	baseObj := contextTestRequest(t, base)
	decoratedObj := contextTestRequest(t, delegated.RequestJSON)
	for _, field := range []string{"messages", "tools", "resolved_tools", "max_output_tokens"} {
		if string(decoratedObj[field]) != string(baseObj[field]) {
			t.Fatalf("field %s changed: %s -> %s", field, baseObj[field], decoratedObj[field])
		}
	}
	// The Turn is the trusted frozen snapshot, never the worker frame.
	for _, provider := range []*contextTestProvider{critique, drama} {
		turns := provider.seenTurns()
		if len(turns) != 1 {
			t.Fatalf("%s turns = %d, want 1", provider.name, len(turns))
		}
		turn := turns[0]
		if turn.RunID != "run_ctx_1" || turn.SessionID != "sess_ctx_1" || turn.OwnerUserID != "alice" ||
			turn.Scope.Type != "asset" || turn.Scope.ID != "asset_1" || turn.StepIndex != 3 ||
			len(turn.Selections) != 1 || turn.Selections[0] != (agentcontextapi.Selection{ID: "sel_1", Kind: "asset", Ref: "asset_1"}) {
			t.Fatalf("%s turn = %+v", provider.name, turn)
		}
	}
	record, ok := stepRunner.contextRecord("alice", "run_ctx_1", "ms_1")
	if !ok {
		t.Fatal("successful step has no context record")
	}
	if len(record.fragments) != 2 || record.fragments[0].Provider != "critique.report.context" ||
		record.fragments[1].Provider != "drama.episode.context" {
		t.Fatalf("record fragments = %+v", record.fragments)
	}
	if len(record.omitted) != 0 || record.used != 40 {
		t.Fatalf("record omitted/used = %+v / %d", record.omitted, record.used)
	}
}

func TestAgentContextStepRequiredFailuresStopBeforeInner(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_req", "sess_ctx_req", "asset", "asset_req", nil)
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":16}`)

	cases := []struct {
		name     string
		provider *contextTestProvider
		wantCode string
	}{
		{"required_missing", &contextTestProvider{name: "required.context", requirement: agentcontextapi.Required}, agentprotocol.CodeUnavailable},
		{"required_error", &contextTestProvider{name: "required.context", requirement: agentcontextapi.Required, err: errors.New("business detail that must not leak")}, agentprotocol.CodeUnavailable},
		{"required_over_budget", &contextTestProvider{name: "required.context", requirement: agentcontextapi.Required, fragments: []agentcontextapi.Fragment{
			{ID: "big", Key: "big", Text: "too big", Tokens: agentContextTokenBudget + 1},
		}}, agentprotocol.CodeInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A second required provider sits after the failing one and must not
			// run once the declared-order runner stopped.
			after := &contextTestProvider{name: "after.context", requirement: agentcontextapi.Required, fragments: []agentcontextapi.Fragment{
				{ID: "after", Key: "after", Text: "after-body", Tokens: 1},
			}}
			inner := &contextTestInner{}
			stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{tc.provider, after}, contextTestNow)
			if err != nil {
				t.Fatalf("newAgentContextStepRunner: %v", err)
			}
			_, err = stepRunner.ModelStep(context.Background(), workerhttp.ModelStepInput{
				WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_req", StepID: "ms_" + tc.name,
				StepIndex: 0, RequestJSON: base,
			})
			if got := contextTestFrameCode(t, err); got != tc.wantCode {
				t.Fatalf("frame code = %q, want %q (%v)", got, tc.wantCode, err)
			}
			if strings.Contains(err.Error(), "business detail") {
				t.Fatalf("provider error prose leaked into frame: %v", err)
			}
			if calls, _ := inner.snapshot(); calls != 0 {
				t.Fatalf("upstream/model runner called %d times after required context failure", calls)
			}
			if after.callCount() != 0 {
				t.Fatalf("provider after the required failure ran %d times", after.callCount())
			}
			if _, ok := stepRunner.contextRecord("alice", "run_ctx_req", "ms_"+tc.name); ok {
				t.Fatal("failed required context must not be recorded as a delivered decoration")
			}
		})
	}
	// A failed required fetch is not cached: once the required context is
	// available the same step proceeds and reaches the inner runner.
	var calls int
	recovering := &contextTestProvider{name: "required.context", requirement: agentcontextapi.Required, fetch: func(agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
		calls++
		if calls == 1 {
			return nil, nil
		}
		return []agentcontextapi.Fragment{{ID: "req", Key: "req:k", Text: "required-body", Tokens: 4}}, nil
	}}
	inner := &contextTestInner{}
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{recovering}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	input := workerhttp.ModelStepInput{WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_req", StepID: "ms_recover", StepIndex: 0, RequestJSON: base}
	if _, err := stepRunner.ModelStep(context.Background(), input); contextTestFrameCode(t, err) != agentprotocol.CodeUnavailable {
		t.Fatalf("first attempt: %v", err)
	}
	if calls != 1 {
		t.Fatalf("first attempt provider calls = %d", calls)
	}
	if _, err := stepRunner.ModelStep(context.Background(), input); err != nil {
		t.Fatalf("recovered attempt: %v", err)
	}
	if calls != 2 {
		t.Fatalf("recovered attempt provider calls = %d, want 2", calls)
	}
	innerCalls, innerInputs := inner.snapshot()
	if innerCalls != 1 || !strings.Contains(contextTestSystem(t, innerInputs[0].RequestJSON), "required-body") {
		t.Fatalf("recovered attempt did not inject required context: calls=%d", innerCalls)
	}
}

func TestAgentContextStepRecordsOptionalOmissionsAndContinues(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_opt", "sess_ctx_opt", "asset", "asset_opt", nil)
	good := &contextTestProvider{name: "required.context", requirement: agentcontextapi.Required, fragments: []agentcontextapi.Fragment{
		{ID: "req", Key: "req:k", Text: "required-body", Tokens: 2},
	}}
	broken := &contextTestProvider{name: "broken.context", requirement: agentcontextapi.Optional, err: errors.New("optional provider exploded")}
	tooBig := &contextTestProvider{name: "big.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "big", Key: "big:k", Text: "too-big-body", Tokens: agentContextTokenBudget},
	}}
	invalid := &contextTestProvider{name: "invalid.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "", Key: "bad", Text: "invalid-body", Tokens: 1},
	}}
	fresh := &contextTestProvider{name: "fresh.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "fresh", Key: "fresh:k", Text: "fresh-body", Tokens: 3},
	}}
	inner := &contextTestInner{}
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{good, broken, tooBig, invalid, fresh}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	out, err := stepRunner.ModelStep(context.Background(), workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_opt", StepID: "ms_opt", StepIndex: 0,
		RequestJSON: []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":16}`),
	})
	if err != nil || out.Text != "" {
		t.Fatalf("optional failures must not fail the step: out=%+v err=%v", out, err)
	}
	calls, inputs := inner.snapshot()
	if calls != 1 {
		t.Fatalf("inner calls = %d, want 1", calls)
	}
	system := contextTestSystem(t, inputs[0].RequestJSON)
	if !strings.Contains(system, "required-body") || !strings.Contains(system, "fresh-body") {
		t.Fatalf("accepted fragments missing: %q", system)
	}
	for _, omittedText := range []string{"too-big-body", "invalid-body", "optional provider exploded"} {
		if strings.Contains(system, omittedText) {
			t.Fatalf("omitted content leaked into system: %q", system)
		}
	}
	record, ok := stepRunner.contextRecord("alice", "run_ctx_opt", "ms_opt")
	if !ok {
		t.Fatal("step record missing")
	}
	if len(record.fragments) != 2 || len(record.omitted) != 3 || record.used != 5 {
		t.Fatalf("record = fragments %d omitted %+v used %d", len(record.fragments), record.omitted, record.used)
	}
	reasons := map[string]string{}
	for _, omitted := range record.omitted {
		reasons[omitted.Provider] = omitted.Reason
	}
	if reasons["broken.context"] != agentcontextapi.ReasonOptionalError ||
		reasons["invalid.context"] != agentcontextapi.ReasonOptionalError ||
		reasons["big.context"] != agentcontextapi.ReasonOverBudget {
		t.Fatalf("omission reasons = %+v", record.omitted)
	}
}

func TestAgentContextStepDedupesAcrossStepsAndReusesRetryRequest(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_dedupe", "sess_ctx_dedupe", "asset", "asset_dedupe", nil)
	var p1Calls, p2Calls int
	p1 := &contextTestProvider{name: "p1.context", requirement: agentcontextapi.Required, fetch: func(agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
		p1Calls++
		if p1Calls == 1 {
			return []agentcontextapi.Fragment{
				{ID: "a", Key: "ka", Text: "body-a", Tokens: 3},
				{ID: "b", Key: "kb", Text: "body-b-old", Tokens: 4},
			}, nil
		}
		return []agentcontextapi.Fragment{
			{ID: "a", Key: "ka", Text: "body-a", Tokens: 3},
			{ID: "b", Key: "kb-v2", Text: "body-b-new", Tokens: 4},
		}, nil
	}}
	p2 := &contextTestProvider{name: "p2.context", requirement: agentcontextapi.Optional, fetch: func(agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
		p2Calls++
		if p2Calls == 1 {
			// Same key as p1's first fragment: deduped across providers.
			return []agentcontextapi.Fragment{{ID: "dup", Key: "ka", Text: "dup-body", Tokens: 9}}, nil
		}
		return []agentcontextapi.Fragment{{ID: "c", Key: "kc", Text: "body-c", Tokens: 5}}, nil
	}}
	inner := &contextTestInner{}
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{p1, p2}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	base0 := []byte(`{"messages":[{"role":"user","content":"first"}],"max_output_tokens":32}`)
	base1 := []byte(`{"messages":[{"role":"user","content":"second"}],"max_output_tokens":32}`)
	step0 := workerhttp.ModelStepInput{WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_dedupe", StepID: "ms_0", StepIndex: 0, RequestJSON: base0}
	step1 := workerhttp.ModelStepInput{WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_dedupe", StepID: "ms_1", StepIndex: 1, RequestJSON: base1}
	if _, err := stepRunner.ModelStep(context.Background(), step0); err != nil {
		t.Fatalf("step 0: %v", err)
	}
	calls, inputs := inner.snapshot()
	if calls != 1 {
		t.Fatalf("inner calls after step 0 = %d", calls)
	}
	system0 := contextTestSystem(t, inputs[0].RequestJSON)
	if strings.Count(system0, "body-a") != 1 || strings.Count(system0, "body-b-old") != 1 {
		t.Fatalf("step 0 system = %q", system0)
	}
	if strings.Contains(system0, "dup-body") {
		t.Fatalf("cross-provider duplicate was injected: %q", system0)
	}
	record0, _ := stepRunner.contextRecord("alice", "run_ctx_dedupe", "ms_0")
	if len(record0.fragments) != 2 || len(record0.omitted) != 1 || record0.omitted[0].Reason != agentcontextapi.ReasonDuplicate ||
		record0.omitted[0].Provider != "p2.context" || record0.used != 7 {
		t.Fatalf("step 0 record = %+v", record0)
	}

	if _, err := stepRunner.ModelStep(context.Background(), step1); err != nil {
		t.Fatalf("step 1: %v", err)
	}
	calls, inputs = inner.snapshot()
	if calls != 2 {
		t.Fatalf("inner calls after step 1 = %d", calls)
	}
	system1 := contextTestSystem(t, inputs[1].RequestJSON)
	for _, want := range []string{"body-a", "body-b-new", "body-c"} {
		if strings.Count(system1, want) != 1 {
			t.Fatalf("step 1 system must carry %q exactly once: %q", want, system1)
		}
	}
	if strings.Contains(system1, "body-b-old") || strings.Contains(system1, "dup-body") {
		t.Fatalf("step 1 system kept a superseded or duplicate body: %q", system1)
	}
	if !(strings.Index(system1, "body-a") < strings.Index(system1, "body-b-new") &&
		strings.Index(system1, "body-b-new") < strings.Index(system1, "body-c")) {
		t.Fatalf("step 1 system order is not declared-provider/ID order: %q", system1)
	}
	record1, _ := stepRunner.contextRecord("alice", "run_ctx_dedupe", "ms_1")
	if len(record1.fragments) != 3 || len(record1.omitted) != 1 ||
		record1.omitted[0].Reason != agentcontextapi.ReasonDuplicate || record1.omitted[0].Key != "ka" || record1.used != 12 {
		t.Fatalf("step 1 record = %+v", record1)
	}
	if p1Calls != 2 || p2Calls != 2 {
		t.Fatalf("provider calls after two steps = %d/%d, want 2/2", p1Calls, p2Calls)
	}

	// Retrying the first durable step with the identical canonical base request
	// reuses the exact decoration: same bytes, same Task fingerprint, no provider
	// call and no second copy of its fragments.
	if _, err := stepRunner.ModelStep(context.Background(), step0); err != nil {
		t.Fatalf("retry step 0: %v", err)
	}
	calls, inputs = inner.snapshot()
	if calls != 3 {
		t.Fatalf("inner calls after retry = %d, want 3", calls)
	}
	if string(inputs[2].RequestJSON) != string(inputs[0].RequestJSON) {
		t.Fatalf("retry request drifted:\nfirst: %s\nretry: %s", inputs[0].RequestJSON, inputs[2].RequestJSON)
	}
	if p1Calls != 2 || p2Calls != 2 {
		t.Fatalf("retry re-ran providers: %d/%d", p1Calls, p2Calls)
	}
	recordRetry, _ := stepRunner.contextRecord("alice", "run_ctx_dedupe", "ms_0")
	if string(recordRetry.request) != string(record0.request) || recordRetry.used != record0.used {
		t.Fatalf("retry decoration drifted: %+v", recordRetry)
	}
}

func TestAgentContextStepRejectsUnboundOrMalformedInput(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_bad", "sess_ctx_bad", "asset", "asset_bad", nil)
	provider := &contextTestProvider{name: "p.context", requirement: agentcontextapi.Optional, fragments: []agentcontextapi.Fragment{
		{ID: "a", Key: "ka", Text: "body-a", Tokens: 1},
	}}
	inner := &contextTestInner{}
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{provider}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":16}`)
	valid := workerhttp.ModelStepInput{WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_bad", StepID: "ms_bad", StepIndex: 0, RequestJSON: base}

	cases := []struct {
		name   string
		mutate func(*workerhttp.ModelStepInput)
		code   string
	}{
		{"empty_step", func(in *workerhttp.ModelStepInput) { in.StepID = "" }, agentprotocol.CodeInvalidValue},
		{"malformed_request", func(in *workerhttp.ModelStepInput) { in.RequestJSON = []byte(`[]`) }, agentprotocol.CodeInvalidValue},
		{"non_string_system", func(in *workerhttp.ModelStepInput) { in.RequestJSON = []byte(`{"messages":[],"system":7}`) }, agentprotocol.CodeInvalidValue},
		{"unknown_owner", func(in *workerhttp.ModelStepInput) { in.OwnerUserID = "bob" }, agentprotocol.CodeRunNotFound},
		{"unknown_run", func(in *workerhttp.ModelStepInput) { in.RunID = "run_ctx_missing" }, agentprotocol.CodeRunNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := valid
			tc.mutate(&input)
			_, err := stepRunner.ModelStep(context.Background(), input)
			if got := contextTestFrameCode(t, err); got != tc.code {
				t.Fatalf("frame code = %q, want %q (%v)", got, tc.code, err)
			}
		})
	}
	if calls, _ := inner.snapshot(); calls != 0 {
		t.Fatalf("inner called %d times for rejected input", calls)
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider called %d times for rejected input", provider.callCount())
	}

	// A snapshot whose frozen run/owner/scope no longer matches the run row is
	// invalid and must fail closed before any provider runs.
	badSnapshots := []string{
		`{"run_id":"other_run","session_id":"s","owner_user_id":"alice","scope":{"type":"asset","id":"asset_bad"},"input":{}}`,
		`{"run_id":"run_ctx_bad","session_id":"s","owner_user_id":"alice","scope":{},"input":{}}`,
		`{"run_id":"run_ctx_bad","session_id":"","owner_user_id":"alice","scope":{"type":"asset","id":"asset_bad"},"input":{}}`,
		`{"run_id":"run_ctx_bad","session_id":"s","owner_user_id":"bob","scope":{"type":"asset","id":"asset_bad"},"input":{}}`,
	}
	for i, snapshot := range badSnapshots {
		if err := st.SaveRunSnapshot(context.Background(), "alice", "run_ctx_bad", snapshot); err != nil {
			t.Fatalf("save bad snapshot %d: %v", i, err)
		}
		_, err := stepRunner.ModelStep(context.Background(), valid)
		if got := contextTestFrameCode(t, err); got != agentprotocol.CodeDefinitionMismatch {
			t.Fatalf("bad snapshot %d frame code = %q, want %q (%v)", i, got, agentprotocol.CodeDefinitionMismatch, err)
		}
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider called %d times for invalid snapshots", provider.callCount())
	}
}

func TestAgentContextStepWithoutFragmentsLeavesRequestByteIdentical(t *testing.T) {
	st := newContextTestStore(t)
	seedContextTestRun(t, st, "alice", "run_ctx_empty", "sess_ctx_empty", "asset", "asset_empty", nil)
	provider := &contextTestProvider{name: "p.context", requirement: agentcontextapi.Optional}
	inner := &contextTestInner{}
	stepRunner, err := newAgentContextStepRunner(inner, st, []agentcontextapi.Provider{provider}, contextTestNow)
	if err != nil {
		t.Fatalf("newAgentContextStepRunner: %v", err)
	}
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":16}`)
	if _, err := stepRunner.ModelStep(context.Background(), workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: "alice", RunID: "run_ctx_empty", StepID: "ms_empty", StepIndex: 0, RequestJSON: base,
	}); err != nil {
		t.Fatalf("ModelStep: %v", err)
	}
	_, inputs := inner.snapshot()
	if len(inputs) != 1 || string(inputs[0].RequestJSON) != string(base) {
		t.Fatalf("empty context changed the request: %s", inputs[0].RequestJSON)
	}
	record, ok := stepRunner.contextRecord("alice", "run_ctx_empty", "ms_empty")
	if !ok || len(record.fragments) != 0 || len(record.omitted) != 0 || record.used != 0 {
		t.Fatalf("empty context record = %+v ok=%v", record, ok)
	}
}

func TestInjectAgentContextKeepsOtherFieldsAndIsDeterministic(t *testing.T) {
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"system":"base","tools":["a.b.c"],"max_output_tokens":9}`)
	block := "[ctx]\nbody\n[/ctx]"
	first, err := injectAgentContext(base, block)
	if err != nil {
		t.Fatalf("injectAgentContext: %v", err)
	}
	second, err := injectAgentContext(base, block)
	if err != nil || string(first) != string(second) {
		t.Fatalf("injection is not deterministic: %v", err)
	}
	if got := contextTestSystem(t, first); got != "base\n\n"+block {
		t.Fatalf("system = %q", got)
	}
	obj := contextTestRequest(t, first)
	baseObj := contextTestRequest(t, base)
	for _, field := range []string{"messages", "tools", "max_output_tokens"} {
		if string(obj[field]) != string(baseObj[field]) {
			t.Fatalf("field %s changed: %s -> %s", field, baseObj[field], obj[field])
		}
	}
}
