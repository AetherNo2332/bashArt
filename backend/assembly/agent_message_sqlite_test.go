package assembly_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
	agenthttp "bashart/backend/capability/agent/surface/http"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type assemblyMessageDefinitions struct {
	def   api.RunDefinition
	err   error
	calls []api.ResolveDefinitionRequest
}

func (f *assemblyMessageDefinitions) Resolve(_ context.Context, req api.ResolveDefinitionRequest) (api.RunDefinition, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return api.RunDefinition{}, f.err
	}
	if req.DefinitionID != "" && req.DefinitionID != f.def.ID {
		return api.RunDefinition{}, api.ErrDefinitionNotFound
	}
	if req.Version != 0 && req.Version != f.def.Version {
		return api.RunDefinition{}, fmt.Errorf("%w: v%d not available", api.ErrDefinitionMismatch, req.Version)
	}
	return f.def, nil
}

type assemblyMessageScopes struct {
	err   error
	calls int
}

func (s *assemblyMessageScopes) CheckScope(_ context.Context, _ dto.Caller, _ dto.ScopeRef) error {
	s.calls++
	return s.err
}

type assemblyMessageAuthorizer struct {
	err    error
	calls  int
	action string
	target api.AuthTarget
}

func (a *assemblyMessageAuthorizer) Authorize(_ context.Context, _ dto.Caller, action string, target api.AuthTarget) error {
	a.calls++
	a.action = action
	a.target = target
	return a.err
}

type assemblyMessageFixture struct {
	store  *store.S
	defs   *assemblyMessageDefinitions
	scopes *assemblyMessageScopes
	auth   *assemblyMessageAuthorizer
	svc    *agenthttp.SendService
}

func assemblyMessageDefinition() api.RunDefinition {
	return api.RunDefinition{
		ID: "def_test", Version: 1, SystemPrompt: "sys", ModelID: "model_a",
		ToolNames: []string{"critique.report.read"},
		Tools: []toolapi.Spec{{Name: "critique.report.read", Version: 2,
			InputSchema: json.RawMessage(`{"type":"object"}`), Write: false, Approval: toolapi.ApprovalNone}},
		MaxSteps: 4, MaxTokensPerStep: 1024, MaxCostMicrocredits: 5000, ModelContextWindow: 8192,
	}
}

func newAssemblyMessageFixture(t *testing.T) *assemblyMessageFixture {
	t.Helper()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-message.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seq := 0
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID:     func() (string, error) { seq++; return fmt.Sprintf("id_%d", seq), nil },
		OwnerGate: agentLifecycleOwnerGate{}, RunOccupancy: agentLifecycleOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &assemblyMessageFixture{store: st, defs: &assemblyMessageDefinitions{def: assemblyMessageDefinition()},
		scopes: &assemblyMessageScopes{}, auth: &assemblyMessageAuthorizer{}}
	svc, err := agenthttp.NewSend(agenthttp.SendDeps{Store: st, Definitions: f.defs, Scopes: f.scopes, Authorizer: f.auth})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

func assemblyMessageFirstSend(key string) dto.SendRequest {
	return dto.SendRequest{
		Caller: dto.Caller{UserID: "alice", SessionID: "auth_session"}, Scope: dto.ScopeRef{Type: "drama", ID: "work_01"},
		IdempotencyKey: key, Text: "hello agent", BudgetMicrocredits: 3000,
		Selections: []dto.Selection{{ID: "sel_1", Kind: "node", Ref: "node_7"}},
	}
}

func TestAgentMessageSendFirstHasNoRunIDEnqueuesOnceAndReplays(t *testing.T) {
	ctx := context.Background()
	f := newAssemblyMessageFixture(t)
	req := assemblyMessageFirstSend("first-key-1")
	first, err := f.svc.Send(ctx, req)
	if err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if first.SessionID == "" || first.MessageID == "" || first.Revision != 1 || first.Replayed || first.RunID != "" {
		t.Fatalf("first send result = %+v (must have no RunID)", first)
	}
	if f.auth.calls != 1 || f.auth.action != api.ActionWriteSession || f.auth.target.OwnerUserID != "alice" ||
		f.auth.target.Scope.Type != "drama" || f.auth.target.Scope.ID != "work_01" {
		t.Fatalf("authorize call = %+v", f.auth)
	}
	if len(f.defs.calls) != 1 || f.defs.calls[0].Version != 0 || f.defs.calls[0].Scope.Type != "drama" {
		t.Fatalf("first send must resolve the server default without a wire version: %+v", f.defs.calls)
	}
	runs, err := f.store.ListSessionRuns(ctx, "alice", first.SessionID, 10)
	if err != nil || len(runs) != 0 {
		t.Fatalf("first send must not create a run: %+v %v", runs, err)
	}
	sess, err := f.store.GetSession(ctx, "alice", first.SessionID)
	if err != nil || sess.DefinitionID != "def_test" || sess.DefinitionVersion != 1 ||
		sess.ScopeType != "drama" || sess.ScopeID != "work_01" {
		t.Fatalf("session binding = %+v %v", sess, err)
	}
	q, msgs, err := f.store.GetQueue(ctx, "alice", first.SessionID)
	if err != nil || len(msgs) != 1 || msgs[0].Status != "queued" || msgs[0].ModelID != "model_a" ||
		msgs[0].BudgetMicrocredits != 3000 || msgs[0].Text != req.Text {
		t.Fatalf("queued first message = %+v %+v %v", q, msgs, err)
	}
	replay, err := f.svc.Send(ctx, req)
	if err != nil {
		t.Fatalf("replay Send: %v", err)
	}
	if !replay.Replayed || replay.SessionID != first.SessionID || replay.MessageID != first.MessageID ||
		replay.Revision != first.Revision || replay.RunID != "" {
		t.Fatalf("replay result = %+v", replay)
	}
	if _, msgs2, _ := f.store.GetQueue(ctx, "alice", first.SessionID); len(msgs2) != 1 {
		t.Fatalf("replay enqueued a second message: %+v", msgs2)
	}
	if f.auth.calls != 1 || len(f.defs.calls) != 1 {
		t.Fatalf("replay must be answered from the durable receipt before reauthorizing: auth=%d defs=%d", f.auth.calls, len(f.defs.calls))
	}
	changed := req
	changed.Text = "different body"
	if _, err := f.svc.Send(ctx, changed); !errors.Is(err, api.ErrIdempotencyReuse) {
		t.Fatalf("same key different body: %v", err)
	}
	if _, msgs3, _ := f.store.GetQueue(ctx, "alice", first.SessionID); len(msgs3) != 1 {
		t.Fatalf("reused key with different body enqueued: %+v", msgs3)
	}
}

func TestAgentMessageSendContinuationKeepsBindingAndRejectsDrift(t *testing.T) {
	ctx := context.Background()
	f := newAssemblyMessageFixture(t)
	first, err := f.svc.Send(ctx, assemblyMessageFirstSend("cont-key-1"))
	if err != nil {
		t.Fatal(err)
	}
	cont := dto.SendRequest{
		Caller: dto.Caller{UserID: "alice"}, SessionID: first.SessionID,
		IdempotencyKey: "cont-key-2", Text: "follow up",
	}
	second, err := f.svc.Send(ctx, cont)
	if err != nil {
		t.Fatalf("continuation: %v", err)
	}
	if second.SessionID != first.SessionID || second.RunID != "" || second.Replayed {
		t.Fatalf("continuation result = %+v", second)
	}
	if len(f.defs.calls) != 2 || f.defs.calls[1].DefinitionID != "def_test" || f.defs.calls[1].Version != 1 ||
		f.defs.calls[1].Scope.Type != "drama" || f.defs.calls[1].Scope.ID != "work_01" {
		t.Fatalf("continuation must resolve the exact session binding, not the default: %+v", f.defs.calls)
	}
	_, msgs, _ := f.store.GetQueue(ctx, "alice", first.SessionID)
	if len(msgs) != 2 {
		t.Fatalf("continuation messages = %d, want 2", len(msgs))
	}
	drifted := assemblyMessageDefinition()
	drifted.Version = 2
	f.defs.def = drifted
	third := cont
	third.IdempotencyKey = "cont-key-3"
	if _, err := f.svc.Send(ctx, third); !errors.Is(err, api.ErrDefinitionMismatch) {
		t.Fatalf("definition drift on continuation must fail closed: %v", err)
	}
	if _, msgs, _ := f.store.GetQueue(ctx, "alice", first.SessionID); len(msgs) != 2 {
		t.Fatalf("drifted continuation enqueued a message: %d", len(msgs))
	}
}

func TestAgentMessageSendRejectsUnauthorizedDisabledScopeAndOutOfDefinitionSelections(t *testing.T) {
	ctx := context.Background()
	f := newAssemblyMessageFixture(t)
	for _, tc := range []struct {
		name string
		edit func(*dto.SendRequest)
		want error
	}{
		{"model", func(r *dto.SendRequest) { r.ModelID = "model_b" }, api.ErrDefinitionMismatch},
		{"budget", func(r *dto.SendRequest) { r.BudgetMicrocredits = 5001 }, api.ErrBudgetExhausted},
		{"skill", func(r *dto.SendRequest) { r.SkillIDs = []string{"skill.x@v1"} }, api.ErrDefinitionMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := assemblyMessageFirstSend("reject-" + tc.name)
			tc.edit(&req)
			if _, err := f.svc.Send(ctx, req); !errors.Is(err, tc.want) {
				t.Fatalf("%s must fail with %v: %v", tc.name, tc.want, err)
			}
		})
	}
	f.auth.err = api.ErrDenied
	if _, err := f.svc.Send(ctx, assemblyMessageFirstSend("deny-key")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("authorization denial: %v", err)
	}
	f.auth.err = nil
	f.scopes.err = fmt.Errorf("%w: drama", api.ErrScopeNotEnabled)
	if _, err := f.svc.Send(ctx, assemblyMessageFirstSend("scope-key")); !errors.Is(err, api.ErrScopeNotEnabled) {
		t.Fatalf("disabled scope: %v", err)
	}
	sessions, _, err := f.store.ListSessionsPage(ctx, "alice", "", "", "", 50)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("rejected sends must leave no session: %+v %v", sessions, err)
	}
}
