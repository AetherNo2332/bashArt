package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/agent/route"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type toolTestProvider struct {
	calls []string
	specs []toolapi.Spec
}

func (p *toolTestProvider) Tools() []toolapi.Spec { return append([]toolapi.Spec(nil), p.specs...) }
func (p *toolTestProvider) Invoke(_ context.Context, call toolapi.Call) (toolapi.Result, error) {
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
		Now: func() time.Time { return now }, NewID: func() (string, error) { return "id_fixed", nil }})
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
