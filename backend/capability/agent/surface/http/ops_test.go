package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type opsTestEnv struct {
	store  *store.S
	db     *sql.DB
	server *httptest.Server
}

func newOpsTestEnv(t *testing.T) *opsTestEnv {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	seq := 0
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite,
		Now: func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return fmt.Sprintf("id_%03d", seq), nil
		},
		OwnerGate:    httpOwnerGate{},
		RunOccupancy: httpRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	send, err := NewSend(SendDeps{Store: st, Definitions: sendUnitDefs{}, Scopes: sendUnitScopes{}, Authorizer: sendUnitAuth{}})
	if err != nil {
		t.Fatal(err)
	}
	mux := nethttp.NewServeMux()
	handler, err := New(Deps{
		Send: send, Store: st,
		ResolveCaller: func(r *nethttp.Request) (dto.Caller, error) {
			user := strings.TrimSpace(r.Header.Get("X-User"))
			if user == "" {
				return dto.Caller{}, errors.New("missing user")
			}
			return dto.Caller{UserID: user}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &opsTestEnv{store: st, db: db, server: server}
}

func (e *opsTestEnv) do(t *testing.T, method, path, user, body string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := nethttp.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-User", user)
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestQueueEditWithdrawPausePromoteAndOwnership(t *testing.T) {
	env := newOpsTestEnv(t)
	ctx := context.Background()
	sent, err := env.store.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_1", IdempotencyKey: "k1", Fingerprint: "fp1",
		Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sid, mid := sent.SessionID, sent.MessageID

	status, raw := env.do(t, "GET", "/agent/sessions/"+sid+"/queue", "alice", "")
	if status != 200 {
		t.Fatalf("get queue status=%d body=%s", status, raw)
	}
	var q struct {
		Revision int64 `json:"revision"`
		Paused   bool  `json:"paused"`
		Items    []struct {
			ID     string `json:"id"`
			Text   string `json:"text"`
			Status string `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &q); err != nil || q.Revision != 1 || q.Paused || len(q.Items) != 1 || q.Items[0].ID != mid {
		t.Fatalf("queue = %s err=%v", raw, err)
	}
	// Pause under revision CAS; stale revision conflicts.
	status, raw = env.do(t, "POST", "/agent/sessions/"+sid+"/queue", "alice", `{"revision":1,"paused":true}`)
	if status != 200 || !strings.Contains(string(raw), `"paused":true`) || !strings.Contains(string(raw), `"revision":2`) {
		t.Fatalf("pause status=%d body=%s", status, raw)
	}
	if status, _ := env.do(t, "POST", "/agent/sessions/"+sid+"/queue", "alice", `{"revision":1,"paused":false}`); status != 409 {
		t.Fatalf("stale pause status=%d want 409", status)
	}
	// Edit queued message under the new revision.
	status, raw = env.do(t, "PATCH", "/agent/sessions/"+sid+"/messages/"+mid, "alice", `{"revision":2,"text":"edited"}`)
	if status != 200 || !strings.Contains(string(raw), `"text":"edited"`) || !strings.Contains(string(raw), `"revision":3`) {
		t.Fatalf("edit status=%d body=%s", status, raw)
	}
	// Promote while paused.
	status, raw = env.do(t, "POST", "/agent/sessions/"+sid+"/queue", "alice",
		fmt.Sprintf(`{"revision":3,"promote_message_id":%q}`, mid))
	if status != 200 || !strings.Contains(string(raw), `"revision":4`) {
		t.Fatalf("promote status=%d body=%s", status, raw)
	}
	// Another account cannot read or mutate the queue.
	if status, _ := env.do(t, "GET", "/agent/sessions/"+sid+"/queue", "bob", ""); status != 404 {
		t.Fatalf("cross-account queue read status=%d want 404", status)
	}
	if status, _ := env.do(t, "POST", "/agent/sessions/"+sid+"/messages/"+mid+"/withdraw", "bob", `{"revision":4}`); status != 404 {
		t.Fatalf("cross-account withdraw status=%d want 404", status)
	}
	// Withdraw removes the queued item and bumps the queue revision.
	status, raw = env.do(t, "POST", "/agent/sessions/"+sid+"/messages/"+mid+"/withdraw", "alice", `{"revision":4}`)
	if status != 200 || !strings.Contains(string(raw), `"revision":5`) || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("withdraw status=%d body=%s", status, raw)
	}
}

func TestArchiveDeleteCleanupWaitsForTerminalRunAndIntentReceipt(t *testing.T) {
	env := newOpsTestEnv(t)
	ctx := context.Background()
	sent, err := env.store.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_1", IdempotencyKey: "k1", Fingerprint: "fp1",
		Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := sent.SessionID
	status, raw := env.do(t, "POST", "/agent/sessions/"+sid+"/archive", "alice", "")
	if status != 200 || !strings.Contains(string(raw), `"status":"archived"`) {
		t.Fatalf("archive status=%d body=%s", status, raw)
	}
	// A queued run keeps cleanup pending after the delete marker is written.
	if err := env.store.CreateRun(ctx, store.Run{ID: "run_live", SessionID: sid, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	status, raw = env.do(t, "DELETE", "/agent/sessions/"+sid, "alice", "")
	if status != 200 || !strings.Contains(string(raw), `"cleanup_pending":true`) {
		t.Fatalf("delete pending status=%d body=%s", status, raw)
	}
	if sess, err := env.store.GetSession(ctx, "alice", sid); err != nil || sess.DeletedAt == nil {
		t.Fatalf("session after delete: %+v %v", sess, err)
	}
	// The delete marker is not applied a second time to another account's view.
	if status, _ := env.do(t, "DELETE", "/agent/sessions/"+sid, "bob", ""); status != 404 {
		t.Fatalf("cross-account delete status=%d want 404", status)
	}
	if _, err := env.store.FinishRunTerminal(ctx, "alice", "run_live", store.TerminalInput{Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	cleaned, err := env.store.CleanupDeletedSessions(ctx, 10)
	if err != nil || cleaned != 1 {
		t.Fatalf("cleanup cleaned=%d err=%v", cleaned, err)
	}
	if _, err := env.store.GetSession(ctx, "alice", sid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cleaned session still present: %v", err)
	}
	// Re-running cleanup is a no-op (re-entrant).
	if cleaned, err := env.store.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("second cleanup cleaned=%d err=%v", cleaned, err)
	}

	// A live receipt intent blocks purging (pending settlement must not be lost).
	sent2, err := env.store.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_1", IdempotencyKey: "k2", Fingerprint: "fp2",
		Text: "second", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid2 := sent2.SessionID
	if err := env.store.CreateRun(ctx, store.Run{ID: "run_intent", SessionID: sid2, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.BeginReceipt(ctx, store.Receipt{OperationKey: "op-1", OwnerUserID: "alice",
		RunID: "run_intent", CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1,
		RequestDigest: "sha256:abc", IntentJSON: "{}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.FinishRunTerminal(ctx, "alice", "run_intent", store.TerminalInput{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	status, raw = env.do(t, "DELETE", "/agent/sessions/"+sid2, "alice", "")
	if status != 200 || !strings.Contains(string(raw), `"cleanup_pending":true`) {
		t.Fatalf("delete with intent status=%d body=%s", status, raw)
	}
	if cleaned, err := env.store.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("cleanup with intent cleaned=%d err=%v", cleaned, err)
	}
	if _, err := env.store.GetReceipt(ctx, "alice", "op-1"); err != nil {
		t.Fatalf("intent receipt was dropped: %v", err)
	}
}

func TestRunEventsSSEStrictResumeAndTerminalClose(t *testing.T) {
	env := newOpsTestEnv(t)
	ctx := context.Background()
	sent, err := env.store.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_1", IdempotencyKey: "k1", Fingerprint: "fp1",
		Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateRun(ctx, store.Run{ID: "run_sse", SessionID: sent.SessionID, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.AppendRunEvent(ctx, "alice", "run_sse", "text", `{"text":"hello"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.AppendRunEvent(ctx, "alice", "run_sse", "tool_call", `{"call_id":"c1","name":"critique.report.read","status":"started"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.FinishRunTerminal(ctx, "alice", "run_sse", store.TerminalInput{Status: "succeeded", FinalText: "done"}); err != nil {
		t.Fatal(err)
	}

	// Full replay from 0: snapshot without id, then strictly ascending ids 1..3,
	// terminal event carries the terminal run snapshot, then the stream closes.
	status, raw := env.do(t, "GET", "/agent/runs/run_sse/events", "alice", "")
	if status != 200 {
		t.Fatalf("sse status=%d body=%s", status, raw)
	}
	body := string(raw)
	if !strings.Contains(body, "event: snapshot") || !strings.Contains(body, "id: 1\n") ||
		!strings.Contains(body, "id: 2\n") || !strings.Contains(body, "id: 3\n") ||
		!strings.Contains(body, "event: terminal") || !strings.Contains(body, `"status":"succeeded"`) ||
		!strings.Contains(body, `"text":"done"`) {
		t.Fatalf("sse body = %s", body)
	}
	// Resume from seq 2 via Last-Event-ID: only seq 3 follows, no duplicates.
	req, _ := nethttp.NewRequest("GET", env.server.URL+"/agent/runs/run_sse/events", nil)
	req.Header.Set("X-User", "alice")
	req.Header.Set("Last-Event-ID", "2")
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resumed, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(resumed), "id: 1\n") || strings.Contains(string(resumed), "id: 2\n") ||
		!strings.Contains(string(resumed), "id: 3\n") || !strings.Contains(string(resumed), "event: snapshot") {
		t.Fatalf("resumed body = %s", resumed)
	}
	// Non-numeric resume cursor is refused; another account sees not found.
	if status, _ := env.do(t, "GET", "/agent/runs/run_sse/events?after=abc", "alice", ""); status != 400 {
		t.Fatalf("bad after status=%d want 400", status)
	}
	if status, _ := env.do(t, "GET", "/agent/runs/run_sse/events", "bob", ""); status != 404 {
		t.Fatalf("cross-account sse status=%d want 404", status)
	}

	// A live stream stays open until the terminal event arrives, then closes.
	if err := env.store.CreateRun(ctx, store.Run{ID: "run_live_sse", SessionID: sent.SessionID, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() {
		req, _ := nethttp.NewRequest("GET", env.server.URL+"/agent/runs/run_live_sse/events", nil)
		req.Header.Set("X-User", "alice")
		resp, err := nethttp.DefaultClient.Do(req)
		if err != nil {
			done <- "request error: " + err.Error()
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		done <- string(body)
	}()
	time.Sleep(60 * time.Millisecond)
	if _, err := env.store.AppendRunEvent(ctx, "alice", "run_live_sse", "text", `{"text":"streamed"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.FinishRunTerminal(ctx, "alice", "run_live_sse", store.TerminalInput{Status: "canceled"}); err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-done:
		if !strings.Contains(body, "streamed") || !strings.Contains(body, "event: terminal") || !strings.Contains(body, `"status":"canceled"`) {
			t.Fatalf("live sse body = %s", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("live SSE did not close after terminal event")
	}
}

func TestRunEventsSSEHidesInternalEventsAndEndsOnTerminal(t *testing.T) {
	env := newOpsTestEnv(t)
	ctx := context.Background()
	sent, err := env.store.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_1", IdempotencyKey: "k-internal-sse", Fingerprint: "fp-internal-sse",
		Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	runID := "run_internal_sse"
	if err := env.store.CreateRun(ctx, store.Run{ID: runID, SessionID: sent.SessionID, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []struct{ kind, payload string }{
		{"control_task", `{"task_id":"task_internal"}`},
		{"text_delta", `{"text":"visible"}`},
		{"tool_batch", `{"batch_id":"batch_internal","calls":[]}`},
		{"checkpoint", `{"checkpoint_id":"cmp_internal","summary":"internal"}`},
	} {
		if _, err := env.store.AppendRunEvent(ctx, "alice", runID, ev.kind, ev.payload); err != nil {
			t.Fatalf("append %s: %v", ev.kind, err)
		}
	}
	if _, err := env.store.FinishRunTerminal(ctx, "alice", runID, store.TerminalInput{Status: "succeeded", FinalText: "done"}); err != nil {
		t.Fatal(err)
	}
	// The post-terminal control-lease release trace is durable run evidence, but
	// it is coordination state and must never appear in the management stream
	// after the terminal close event.
	if err := env.store.RecordControlLeaseRelease(ctx, store.ControlLeaseRelease{
		RunID: runID, UserID: "alice", TaskID: "task_internal", WorkerID: "worker-1",
		Fence: 2, Status: "succeeded", Reason: "succeeded", State: "released",
	}); err != nil {
		t.Fatal(err)
	}

	status, raw := env.do(t, "GET", "/agent/runs/"+runID+"/events", "alice", "")
	if status != 200 {
		t.Fatalf("sse status=%d body=%s", status, raw)
	}
	body := string(raw)
	for _, want := range []string{"event: snapshot", "event: text_delta", "id: 2\n", "event: terminal", `"text":"done"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("sse body missing %q: %s", want, body)
		}
	}
	for _, hidden := range []string{"control_task", "control_lease_release", "tool_batch", "checkpoint", "task_internal", "batch_internal", "cmp_internal"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("sse leaked internal event %q: %s", hidden, body)
		}
	}
	if strings.LastIndex(body, "event: terminal") < strings.LastIndex(body, "event: text_delta") {
		t.Fatalf("terminal must follow the visible events: %s", body)
	}
	if tail := body[strings.LastIndex(body, "event: terminal")+len("event: terminal"):]; strings.Contains(tail, "event:") {
		t.Fatalf("sse emitted an event after terminal: %s", body)
	}

	// Reconnecting just after the terminal event (last publicly visible id 5)
	// skips the hidden release trace (seq 6), emits only the resume snapshot and
	// closes instead of hanging for more work.
	req, _ := nethttp.NewRequest("GET", env.server.URL+"/agent/runs/"+runID+"/events", nil)
	req.Header.Set("X-User", "alice")
	req.Header.Set("Last-Event-ID", "5")
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resumed, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(resumed), "event: snapshot") || strings.Contains(string(resumed), "control_lease_release") ||
		strings.Contains(string(resumed), "event: terminal") || strings.Contains(string(resumed), "id: 6\n") {
		t.Fatalf("resume after terminal body = %s", resumed)
	}
}
