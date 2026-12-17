package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func newTestStore(t *testing.T) (*S, *sql.DB, time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	seq := 0
	s, err := New(Deps{
		DB: WrapSQL(db), Dialect: SQLite,
		Now: func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return fmt.Sprintf("id_%03d", seq), nil
		},
		OwnerGate:    newTestOwnerGate(),
		RunOccupancy: newTestRunOccupancy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, now
}

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestApplyDialectAgentMigrationsTwiceIsIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "twice.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'agent_%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 12 {
		t.Fatalf("agent tables = %d, want 12", n)
	}
	for _, table := range []string{
		"agent_sessions", "agent_session_queues", "agent_messages", "agent_send_requests",
		"agent_runs", "agent_run_snapshots", "agent_run_events", "agent_run_checkpoints",
		"agent_approvals", "agent_approval_decisions", "agent_receipts", "agent_memories",
	} {
		var found string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&found); err != nil {
			t.Errorf("missing table %s: %v", table, err)
		}
	}
}

func firstSend(userID, key, fp string) SendInput {
	return SendInput{
		UserID: userID, ScopeType: "canvas", ScopeID: "canvas_01",
		IdempotencyKey: key, Fingerprint: fp, Text: "hello world",
		DefinitionID: "def_canvas", DefinitionVersion: 1, ModelID: "model_a",
		SelectionsJSON: `[{"id":"sel_1"}]`, SkillIDsJSON: `["skill.x@v1"]`, BudgetMicrocredits: 5000, Mode: "queue",
	}
}

func TestSendFirstIsAtomicIdempotentAndStartsWithoutRun(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	in := firstSend("alice", "idem-1", "fp-1")
	out, err := s.SendFirst(ctx, in)
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	if out.SessionID == "" || out.MessageID == "" || out.Revision != 1 || out.Replayed {
		t.Fatalf("first output = %+v", out)
	}
	if countRows(t, db, "agent_sessions") != 1 || countRows(t, db, "agent_session_queues") != 1 ||
		countRows(t, db, "agent_messages") != 1 || countRows(t, db, "agent_send_requests") != 1 ||
		countRows(t, db, "agent_runs") != 0 {
		t.Fatal("first send wrote the wrong row counts or created a run")
	}
	sess, err := s.GetSession(ctx, "alice", out.SessionID)
	if err != nil || sess.DefinitionID != "def_canvas" || sess.DefinitionVersion != 1 || sess.Title != "hello world" {
		t.Fatalf("first-send session = %+v %v", sess, err)
	}
	if _, err := s.GetSession(ctx, "bob", out.SessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other owner must not read the session: %v", err)
	}

	replay, err := s.SendFirst(ctx, in)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !replay.Replayed || replay.SessionID != out.SessionID || replay.MessageID != out.MessageID || replay.Revision != out.Revision {
		t.Fatalf("replay did not return the original result: %+v", replay)
	}
	if countRows(t, db, "agent_messages") != 1 || countRows(t, db, "agent_sessions") != 1 {
		t.Fatal("replay wrote a second message or session")
	}
	changed := in
	changed.Fingerprint = "fp-other"
	changed.Text = "different body"
	if _, err := s.SendFirst(ctx, changed); !errors.Is(err, ErrIdempotencyReuse) {
		t.Fatalf("same key with a different body: want ErrIdempotencyReuse, got %v", err)
	}
	if countRows(t, db, "agent_messages") != 1 {
		t.Fatal("idempotency reuse wrote a message")
	}

	// The idempotency key is scoped by owner: bob may use the same key.
	bob, err := s.SendFirst(ctx, firstSend("bob", "idem-1", "fp-1"))
	if err != nil || bob.SessionID == out.SessionID || bob.MessageID == out.MessageID {
		t.Fatalf("owner-scoped key: %+v %v", bob, err)
	}
	if _, err := s.GetMessage(ctx, "bob", out.MessageID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other owner must not read the message: %v", err)
	}

	// Continuing an existing session appends a message and bumps the queue revision.
	next := firstSend("alice", "idem-2", "fp-2")
	next.SessionID = out.SessionID
	next.ScopeType, next.ScopeID = "", ""
	next.DefinitionID, next.DefinitionVersion = "", 0
	out2, err := s.SendFirst(ctx, next)
	if err != nil {
		t.Fatalf("second send: %v", err)
	}
	if out2.SessionID != out.SessionID || out2.Revision != 2 || out2.MessageID == out.MessageID {
		t.Fatalf("second send = %+v", out2)
	}
	if countRows(t, db, "agent_sessions") != 2 { // alice + bob
		t.Fatal("continuing a session created another session")
	}

	// Empty text fails before any write.
	empty := firstSend("carol", "idem-empty", "fp-empty")
	empty.Text = "  "
	if _, err := s.SendFirst(ctx, empty); err == nil {
		t.Fatal("empty text must fail")
	}
	if countRows(t, db, "agent_sessions") != 2 {
		t.Fatal("failed send left a session behind")
	}
}

func TestSessionLifecycleOwnerScoped(t *testing.T) {
	s, _, now := newTestStore(t)
	ctx := context.Background()
	sess := Session{
		ID: "sess_a", UserID: "alice", ScopeType: "canvas", ScopeID: "canvas_01",
		DefinitionID: "def_canvas", DefinitionVersion: 1, Title: "first",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	// Re-creating the same id fails and its queue insert is rolled back.
	dup := sess
	dup.UserID = "bob"
	if err := s.CreateSession(ctx, dup); err == nil {
		t.Fatal("duplicate session id must fail")
	}
	if got, _ := s.GetSession(ctx, "alice", "sess_a"); got.ID != "sess_a" {
		t.Fatal("failed duplicate changed the original")
	}
	var qcount int
	// queue rows for sess_a must still be exactly one
	rows, err := s.db.Query(ctx, s.sql(`SELECT COUNT(*) FROM agent_session_queues WHERE session_id=?`), "sess_a")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		_ = rows.Scan(&qcount)
	}
	rows.Close()
	if qcount != 1 {
		t.Fatalf("queue rows for sess_a = %d, want 1", qcount)
	}

	if _, err := s.GetSession(ctx, "bob", "sess_a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner get: %v", err)
	}
	if _, err := s.RenameSession(ctx, "bob", "sess_a", "hacked"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner rename: %v", err)
	}
	renamed, err := s.RenameSession(ctx, "alice", "sess_a", "new title")
	if err != nil || renamed.Title != "new title" {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	// A second session in another scope.
	if err := s.CreateSession(ctx, Session{ID: "sess_b", UserID: "alice", ScopeType: "canvas", ScopeID: "canvas_02",
		DefinitionID: "def_canvas", DefinitionVersion: 1, Title: "b"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListSessions(ctx, "alice", "canvas", "canvas_01", 10)
	if err != nil || len(list) != 1 || list[0].ID != "sess_a" {
		t.Fatalf("scoped list: %+v %v", list, err)
	}
	all, _ := s.ListSessions(ctx, "alice", "", "", 10)
	if len(all) != 2 {
		t.Fatalf("all list len = %d", len(all))
	}
	archived, err := s.ArchiveSession(ctx, "alice", "sess_a")
	if err != nil || archived.Status != "archived" || archived.ArchivedAt == nil {
		t.Fatalf("archive: %+v %v", archived, err)
	}
	deleted, err := s.SoftDeleteSession(ctx, "alice", "sess_a")
	if err != nil || deleted.DeletedAt == nil {
		t.Fatalf("soft delete: %+v %v", deleted, err)
	}
	all, _ = s.ListSessions(ctx, "alice", "", "", 10)
	if len(all) != 1 || all[0].ID != "sess_b" {
		t.Fatalf("deleted session still listed: %+v", all)
	}
}

func TestQueueRevisionCasPausePromoteWithdrawEditAndClaim(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	first, err := s.SendFirst(ctx, firstSend("alice", "k1", "fp1"))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sid := first.SessionID
	q, items, err := s.GetQueue(ctx, "alice", sid)
	if err != nil || q.Revision != 1 || q.Paused || len(items) != 1 || items[0].Status != "queued" {
		t.Fatalf("queue after send: %+v %+v %v", q, items, err)
	}
	if _, err := s.UpdateQueue(ctx, "alice", sid, 0, nil, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision update: %v", err)
	}
	trueVal := true
	q, err = s.UpdateQueue(ctx, "alice", sid, 1, &trueVal, "")
	if err != nil || !q.Paused || q.Revision != 2 {
		t.Fatalf("pause: %+v %v", q, err)
	}
	// Normal claim is rejected while paused and does not bump the revision.
	if _, err := s.ClaimQueuedMessage(ctx, "alice", sid, first.MessageID, 2); !errors.Is(err, ErrQueuePaused) {
		t.Fatalf("paused claim: want ErrQueuePaused, got %v", err)
	}
	if got, _, _ := s.GetQueue(ctx, "alice", sid); got.Revision != 2 {
		t.Fatalf("paused claim changed revision: %+v", got)
	}
	// Explicit promotion allows exactly that message through while paused.
	q, err = s.UpdateQueue(ctx, "alice", sid, 2, nil, first.MessageID)
	if err != nil || q.Revision != 3 {
		t.Fatalf("promote: %+v %v", q, err)
	}
	claimed, err := s.ClaimQueuedMessage(ctx, "alice", sid, first.MessageID, 3)
	if err != nil || claimed.Status != "claimed" || claimed.Revision != 4 || claimed.ClaimedAt == nil {
		t.Fatalf("claim after promote: %+v %v", claimed, err)
	}
	// Withdraw a second queued message under a revision CAS.
	second := firstSend("alice", "k2", "fp2")
	second.SessionID = sid
	second.ScopeType, second.ScopeID, second.DefinitionID, second.DefinitionVersion = "", "", "", 0
	s2, err := s.SendFirst(ctx, second)
	if err != nil || s2.Revision != 5 {
		t.Fatalf("second send: %+v %v", s2, err)
	}
	if _, err := s.WithdrawMessage(ctx, "alice", sid, s2.MessageID, 4); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale withdraw: %v", err)
	}
	q, err = s.WithdrawMessage(ctx, "alice", sid, s2.MessageID, 5)
	if err != nil || q.Revision != 6 {
		t.Fatalf("withdraw: %+v %v", q, err)
	}
	if m, _ := s.GetMessage(ctx, "alice", s2.MessageID); m.Status != "withdrawn" {
		t.Fatalf("withdrawn message status = %s", m.Status)
	}
	if _, _, err := s.GetQueue(ctx, "alice", sid); err != nil {
		t.Fatal(err)
	}
	// Edit a third queued message.
	third := second
	third.IdempotencyKey = "k3"
	third.Fingerprint = "fp3"
	s3, err := s.SendFirst(ctx, third)
	if err != nil {
		t.Fatalf("third send: %v", err)
	}
	if s3.Revision != 7 {
		t.Fatalf("third revision = %d, want 7", s3.Revision)
	}
	if _, err := s.EditQueuedMessage(ctx, "alice", sid, s3.MessageID, "changed", 6); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	edited, err := s.EditQueuedMessage(ctx, "alice", sid, s3.MessageID, "changed text", 7)
	if err != nil || edited.Text != "changed text" || edited.Revision != 8 {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	if _, err := s.UpdateQueue(ctx, "bob", sid, 8, &trueVal, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner queue operation: %v", err)
	}
	// The withdrawn message no longer appears in the queue list.
	_, items, _ = s.GetQueue(ctx, "alice", sid)
	for _, it := range items {
		if it.ID == s2.MessageID {
			t.Fatal("withdrawn message is still listed")
		}
	}
	var _ = db
}
