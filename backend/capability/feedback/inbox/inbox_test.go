package inbox

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type seqIDGen struct{ id string }

func (g *seqIDGen) NewID() (string, error) { return g.id, nil }

type fakeAudit struct{ entries []audit.Entry }

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry audit.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

type fakeAdmin struct {
	allow bool
	err   error
}

func (a fakeAdmin) IsAdmin(context.Context, string) (bool, error) { return a.allow, a.err }

type fakeStore struct {
	rows      map[string]api.Feedback
	lastMine  api.ListMineQuery
	lastAdmin api.AdminListQuery
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]api.Feedback{}} }

func (s *fakeStore) Create(_ context.Context, fb api.Feedback, then func(tx.Tx) error) (api.Feedback, error) {
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	s.rows[fb.ID] = fb
	return fb, nil
}

func (s *fakeStore) Get(_ context.Context, id string) (api.Feedback, bool, error) {
	fb, ok := s.rows[id]
	return fb, ok, nil
}

func (s *fakeStore) ListMine(_ context.Context, userID string, query api.ListMineQuery) ([]api.Feedback, int64, error) {
	s.lastMine = query
	var out []api.Feedback
	for _, fb := range s.rows {
		if fb.UserID == userID {
			out = append(out, fb)
		}
	}
	return out, int64(len(out)), nil
}

func (s *fakeStore) AdminList(_ context.Context, query api.AdminListQuery) ([]api.Feedback, int64, error) {
	s.lastAdmin = query
	var out []api.Feedback
	for _, fb := range s.rows {
		out = append(out, fb)
	}
	return out, int64(len(out)), nil
}

func (s *fakeStore) Update(_ context.Context, fb api.Feedback, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	cur, ok := s.rows[fb.ID]
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if cur.Revision != expectedRevision {
		return api.Feedback{}, api.ErrConflict
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	s.rows[fb.ID] = fb
	return fb, nil
}

func (s *fakeStore) Archive(_ context.Context, id string, archivedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	cur, ok := s.rows[id]
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if cur.Revision != expectedRevision {
		return api.Feedback{}, api.ErrConflict
	}
	if cur.Status == api.StatusArchived {
		return cur, nil
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	cur.Status = api.StatusArchived
	cur.ArchivedAt = &archivedAt
	cur.UpdatedAt = archivedAt
	cur.Revision = expectedRevision + 1
	s.rows[id] = cur
	return cur, nil
}

func (s *fakeStore) Delete(_ context.Context, id string, then func(tx.Tx) error) error {
	if _, ok := s.rows[id]; !ok {
		return api.ErrNotFound
	}
	if then != nil {
		if err := then(nil); err != nil {
			return err
		}
	}
	delete(s.rows, id)
	return nil
}

func newTestInbox(t *testing.T, st *fakeStore, adm adminCheck) (*T, *fakeAudit) {
	t.Helper()
	aud := &fakeAudit{}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	inb, err := New(Deps{
		Store:      st,
		Audit:      aud,
		Clock:      fixedClock{now: now},
		IDGen:      &seqIDGen{id: "fb-1"},
		AdminCheck: adm,
	})
	if err != nil {
		t.Fatalf("new inbox: %v", err)
	}
	return inb, aud
}

func TestSubmitValidationBoundsByRunes(t *testing.T) {
	inb, _ := newTestInbox(t, newFakeStore(), fakeAdmin{allow: true})
	ctx := context.Background()

	// Exact rune limits succeed even with multi-byte Chinese characters.
	title120 := strings.Repeat("反", api.MaxTitleRunes)
	content4000 := strings.Repeat("馈", api.MaxContentRunes)
	created, err := inb.Submit(ctx, "user-1", api.SubmitRequest{
		Category: " BUG ", Title: " " + title120 + " ", Content: content4000,
	})
	if err != nil {
		t.Fatalf("valid boundary submit failed: %v", err)
	}
	if created.Category != api.CategoryBug || created.Status != api.StatusOpen || created.Revision != 1 {
		t.Fatalf("created = %+v", created)
	}

	cases := []struct {
		name  string
		actor string
		req   api.SubmitRequest
		want  error
	}{
		{"missing actor", " ", api.SubmitRequest{Category: api.CategoryBug, Title: "t", Content: "c"}, api.ErrUnauthenticated},
		{"bad category", "u1", api.SubmitRequest{Category: "spam", Title: "t", Content: "c"}, api.ErrInvalid},
		{"empty title", "u1", api.SubmitRequest{Category: api.CategoryBug, Title: "   ", Content: "c"}, api.ErrInvalid},
		{"title too long", "u1", api.SubmitRequest{Category: api.CategoryBug, Title: strings.Repeat("a", api.MaxTitleRunes+1), Content: "c"}, api.ErrInvalid},
		{"empty content", "u1", api.SubmitRequest{Category: api.CategoryBug, Title: "t", Content: ""}, api.ErrInvalid},
		{"content too long", "u1", api.SubmitRequest{Category: api.CategoryBug, Title: "t", Content: strings.Repeat("a", api.MaxContentRunes+1)}, api.ErrInvalid},
	}
	for _, tc := range cases {
		if _, err := inb.Submit(ctx, tc.actor, tc.req); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestStatusTransitionsAndArchivedReadOnly(t *testing.T) {
	st := newFakeStore()
	inb, aud := newTestInbox(t, st, fakeAdmin{allow: true})
	ctx := context.Background()

	created, err := inb.Submit(ctx, "u1", api.SubmitRequest{Category: api.CategoryOther, Title: "T", Content: "C"})
	if err != nil {
		t.Fatal(err)
	}

	// open -> resolved
	resolved := api.StatusResolved
	fb, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{Status: &resolved, ExpectedRevision: 1})
	if err != nil || fb.Status != api.StatusResolved || fb.Revision != 2 {
		t.Fatalf("open->resolved = %+v err=%v", fb, err)
	}

	// resolved -> open is disallowed
	open := api.StatusOpen
	if _, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{Status: &open, ExpectedRevision: 2}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("resolved->open err = %v, want ErrConflict", err)
	}

	// resolved -> in_progress is allowed
	inProg := api.StatusInProgress
	fb, err = inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{Status: &inProg, ExpectedRevision: 2})
	if err != nil || fb.Status != api.StatusInProgress || fb.Revision != 3 {
		t.Fatalf("resolved->in_progress = %+v err=%v", fb, err)
	}

	// Empty reply clears replied_by / replied_at; non-empty sets them.
	reply := "Working on it"
	fb, err = inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{AdminReply: &reply, ExpectedRevision: 3})
	if err != nil || fb.RepliedBy != "admin-1" || fb.RepliedAt == nil || fb.Revision != 4 {
		t.Fatalf("set reply = %+v err=%v", fb, err)
	}
	empty := "   "
	fb, err = inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{AdminReply: &empty, ExpectedRevision: 4})
	if err != nil || fb.AdminReply != "" || fb.RepliedBy != "" || fb.RepliedAt != nil || fb.Revision != 5 {
		t.Fatalf("clear reply = %+v err=%v", fb, err)
	}

	// Overlong reply rejected.
	tooLong := strings.Repeat("答", api.MaxAdminReplyRune+1)
	if _, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{AdminReply: &tooLong, ExpectedRevision: 5}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("overlong reply err = %v, want ErrInvalid", err)
	}

	// Missing update fields or non-positive expected revision rejected.
	if _, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{ExpectedRevision: 5}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty patch err = %v, want ErrInvalid", err)
	}
	if _, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{Status: &inProg, ExpectedRevision: 0}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("zero expected revision err = %v, want ErrInvalid", err)
	}

	// Archive via AdminArchive and ensure repeat is idempotent with no extra audit.
	arch, err := inb.AdminArchive(ctx, "admin-1", created.ID, 5)
	if err != nil || arch.Status != api.StatusArchived || arch.Revision != 6 || arch.ArchivedAt == nil {
		t.Fatalf("archive = %+v err=%v", arch, err)
	}
	again, err := inb.AdminArchive(ctx, "admin-1", created.ID, 6)
	if err != nil || again.Revision != 6 {
		t.Fatalf("repeat archive = %+v err=%v", again, err)
	}
	if _, err := inb.AdminArchive(ctx, "admin-1", created.ID, 5); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale archive err = %v, want ErrConflict", err)
	}

	// Reply update on archived row is rejected.
	if _, err := inb.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{AdminReply: &reply, ExpectedRevision: 6}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("reply on archived err = %v, want ErrConflict", err)
	}

	// 4 updates + 1 archive = 5 audit entries.
	if len(aud.entries) != 5 {
		t.Fatalf("audit count = %d, want 5", len(aud.entries))
	}
}

func TestPaginationClampingAndFilterValidation(t *testing.T) {
	st := newFakeStore()
	inb, _ := newTestInbox(t, st, fakeAdmin{allow: true})
	ctx := context.Background()

	mine, err := inb.ListMine(ctx, "u1", api.ListMineQuery{Page: 0, PageSize: 999, Status: " OPEN "})
	if err != nil {
		t.Fatalf("list mine: %v", err)
	}
	if mine.Page != 1 || mine.PageSize != api.MaxPageSize || st.lastMine.Status != api.StatusOpen {
		t.Fatalf("mine = %+v lastMine=%+v", mine, st.lastMine)
	}

	admin, err := inb.AdminList(ctx, api.AdminListQuery{Page: -3, PageSize: 0, Category: " BILLING ", UserID: " u1 ", Keyword: " hi "})
	if err != nil {
		t.Fatalf("admin list: %v", err)
	}
	if admin.Page != 1 || admin.PageSize != api.DefaultPageSize || st.lastAdmin.Category != api.CategoryBilling || st.lastAdmin.UserID != "u1" || st.lastAdmin.Keyword != "hi" {
		t.Fatalf("admin = %+v lastAdmin=%+v", admin, st.lastAdmin)
	}

	if _, err := inb.ListMine(ctx, "u1", api.ListMineQuery{Status: "unknown"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad status filter = %v, want ErrInvalid", err)
	}
	if _, err := inb.AdminList(ctx, api.AdminListQuery{Category: "unknown"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad category filter = %v, want ErrInvalid", err)
	}
}

func TestAdminCheckErrorFailsClosed(t *testing.T) {
	inb, _ := newTestInbox(t, newFakeStore(), fakeAdmin{err: errors.New("authz down")})
	if err := inb.AdminDelete(context.Background(), "admin-1", "fb-1"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("authz err = %v, want ErrUnavailable", err)
	}

	inbDenied, _ := newTestInbox(t, newFakeStore(), fakeAdmin{allow: false})
	if err := inbDenied.AdminDelete(context.Background(), "user-1", "fb-1"); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("denied err = %v, want ErrForbidden", err)
	}
}
