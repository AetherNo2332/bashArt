package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSessionListCursorPagesAreStableAndOpaque(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	for i := 1; i <= 5; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := s.CreateSession(ctx, Session{
			ID: "s_c_" + string(rune('0'+i)), UserID: "alice", ScopeType: "canvas", ScopeID: "c1",
			DefinitionID: "def_canvas", DefinitionVersion: 1, Title: "t", CreatedAt: ts, UpdatedAt: ts,
		}); err != nil {
			t.Fatalf("create session %d: %v", i, err)
		}
	}
	if err := s.CreateSession(ctx, Session{
		ID: "s_c_other", UserID: "alice", ScopeType: "canvas", ScopeID: "c2",
		DefinitionID: "def_canvas", DefinitionVersion: 1, Title: "other", CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	var page []Session
	var cursor string
	for round := 0; round < 3; round++ {
		var err error
		page, cursor, err = s.ListSessionsPage(ctx, "alice", "canvas", "c1", cursor, 2)
		if err != nil {
			t.Fatalf("page %d: %v", round, err)
		}
		for _, sess := range page {
			if seen[sess.ID] {
				t.Fatalf("cursor page repeated session %s", sess.ID)
			}
			seen[sess.ID] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("paged sessions = %d, want 5", len(seen))
	}
	if cursor != "" {
		t.Fatalf("expected no next cursor after last page, got %q", cursor)
	}
	first, next, err := s.ListSessionsPage(ctx, "alice", "canvas", "c1", "", 2)
	if err != nil || len(first) != 2 || next == "" {
		t.Fatalf("first page: len=%d next=%q err=%v", len(first), next, err)
	}
	if first[0].ID != "s_c_5" || first[1].ID != "s_c_4" {
		t.Fatalf("first page is not newest-first: %+v", first)
	}
	if _, _, err := s.ListSessionsPage(ctx, "alice", "canvas", "c1", "not-a-cursor", 2); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad cursor must be refused: %v", err)
	}
	if bob, _, err := s.ListSessionsPage(ctx, "bob", "canvas", "c1", "", 2); err != nil || len(bob) != 0 {
		t.Fatalf("cross-owner page leaked: %+v %v", bob, err)
	}
}

func TestContinuationKeepsDefinitionBinding(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	in := firstSend("alice", "bind-1", "bind-fp-1")
	out, err := s.SendFirst(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	next := firstSend("alice", "bind-2", "bind-fp-2")
	next.SessionID = out.SessionID
	next.ScopeType, next.ScopeID = "", ""
	next.DefinitionID, next.DefinitionVersion = "def_other", 9
	if _, err := s.SendFirst(ctx, next); !errors.Is(err, ErrConflict) {
		t.Fatalf("rebinding definition on continuation must be refused: %v", err)
	}
	if got := countRows(t, db, "agent_messages"); got != 1 {
		t.Fatalf("refused continuation wrote %d messages", got)
	}
	sess, _ := s.GetSession(ctx, "alice", out.SessionID)
	if sess.DefinitionID != "def_canvas" || sess.DefinitionVersion != 1 {
		t.Fatalf("session definition changed: %+v", sess)
	}
	next.DefinitionID, next.DefinitionVersion = "def_canvas", 1
	if _, err := s.SendFirst(ctx, next); err != nil {
		t.Fatalf("same definition continuation must work: %v", err)
	}
}
