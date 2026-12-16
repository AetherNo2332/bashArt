package workerhttp

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

func TestDispatcherTickBindsRunAndSubmitsControlLease(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "canvas", ScopeID: "canvas_01", IdempotencyKey: "dispatch-key-1",
		Fingerprint: "dispatch-fp-1", Text: "hello", DefinitionID: "def_canvas", DefinitionVersion: 1,
		ModelID: "model_a", SelectionsJSON: "[]", SkillIDsJSON: "[]", BudgetMicrocredits: 5000, Mode: "queue",
	})
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	var gotPrincipal taskapi.Principal
	var gotSubmission *taskapi.Submission
	d, err := NewDispatcher(DispatcherDeps{
		Store: st, Now: func() time.Time { return now },
		NewID: func() (string, error) { return "run_disp_01", nil },
		TaskPrincipal: func(_ context.Context, userID string) (identityapi.Principal, error) {
			return identityapi.Principal{UserID: userID, OwnerKind: "user", Actor: userID, Role: "user", Status: "active",
				Capabilities: []identityapi.Capability{"write"}, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}, nil
		},
		SubmitControlLease: func(_ context.Context, p taskapi.Principal, s taskapi.Submission) (taskapi.Handle, error) {
			gotPrincipal = p
			sc := s
			gotSubmission = &sc
			return taskapi.Handle{TaskID: "task_run_01", Status: "queued"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	processed, err := d.Tick(ctx, 10)
	if err != nil || processed != 1 {
		t.Fatalf("Tick: processed=%d err=%v", processed, err)
	}
	if gotSubmission == nil {
		t.Fatal("SubmitControlLease was not called")
	}
	s := *gotSubmission
	if s.ConsumerKind != "agent" || s.BusinessRef != "run_disp_01" || s.IdempotencyKey != "agent.run:run_disp_01" ||
		s.Target.Kind != "agent" || s.Target.ID != "alice" || s.Intent.Capability != "agent.run" || s.Intent.Operation != "run" {
		t.Fatalf("submitted control lease = %+v", s)
	}
	if gotPrincipal.UserID != "alice" || gotPrincipal.Status != "active" || len(gotPrincipal.Capabilities) != 1 || gotPrincipal.Capabilities[0] != "write" {
		t.Fatalf("task principal = %+v", gotPrincipal)
	}
	run, err := st.GetRun(ctx, "alice", "run_disp_01")
	if err != nil || run.SessionID != sent.SessionID || run.MessageID == "" || run.Model != "model_a" {
		t.Fatalf("bound run = %+v %v", run, err)
	}
	q, _, _ := st.GetQueue(ctx, "alice", sent.SessionID)
	if q.ActiveRunID != "run_disp_01" {
		t.Fatalf("queue active run = %q", q.ActiveRunID)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 {
		t.Fatalf("second tick: n=%d err=%v", n, err)
	}
	if err := st.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 {
		t.Fatalf("tick after finish: n=%d err=%v", n, err)
	}
	if _, err := NewDispatcher(DispatcherDeps{}); err == nil {
		t.Fatal("NewDispatcher with missing deps must fail")
	}
}
