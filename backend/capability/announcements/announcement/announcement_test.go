package announcement

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type fakeSink struct{ entries []audit.Entry }

func (f *fakeSink) AppendTx(_ context.Context, _ tx.Tx, entry audit.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

type fakeAnnStore struct {
	anns  map[string]api.Announcement
	reads map[string]map[string]time.Time
}

func newFakeAnnStore() *fakeAnnStore {
	return &fakeAnnStore{anns: map[string]api.Announcement{}, reads: map[string]map[string]time.Time{}}
}

func (s *fakeAnnStore) Create(_ context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	s.anns[ann.ID] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *fakeAnnStore) Update(_ context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	s.anns[ann.ID] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *fakeAnnStore) Close(_ context.Context, id string, closedAt time.Time, then func(tx.Tx) error) (api.Announcement, error) {
	ann := s.anns[id]
	ann.Status = api.StatusClosed
	ann.ClosedAt = &closedAt
	s.anns[id] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *fakeAnnStore) Page(_ context.Context, _ api.AdminAnnouncementQuery) ([]api.Announcement, int64, error) {
	rows := make([]api.Announcement, 0, len(s.anns))
	for _, ann := range s.anns {
		rows = append(rows, ann)
	}
	return rows, int64(len(rows)), nil
}

func (s *fakeAnnStore) Feed(_ context.Context, _ string) ([]api.AnnouncementFeedItem, int64, error) {
	items := []api.AnnouncementFeedItem{}
	for _, ann := range s.anns {
		items = append(items, api.AnnouncementFeedItem{Announcement: ann})
	}
	return items, int64(len(items)), nil
}

func (s *fakeAnnStore) MarkRead(_ context.Context, userID string, ids []string, at time.Time) error {
	if s.reads[userID] == nil {
		s.reads[userID] = map[string]time.Time{}
	}
	for _, id := range ids {
		s.reads[userID][id] = at
	}
	return nil
}

func (s *fakeAnnStore) GetAnnouncement(_ context.Context, id string) (api.Announcement, bool, error) {
	ann, ok := s.anns[id]
	return ann, ok, nil
}

func newTestFacade(t *testing.T, store *fakeAnnStore) (*T, *fakeSink) {
	t.Helper()
	sink := &fakeSink{}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f, err := New(Deps{
		Store: store,
		Audit: sink,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "ann-id-1", nil },
	})
	if err != nil {
		t.Fatalf("new facade: %v", err)
	}
	return f, sink
}

func TestCreateAnnouncementPersistsAndAudits(t *testing.T) {
	store := newFakeAnnStore()
	f, sink := newTestFacade(t, store)

	ann, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "维护公告", Content: "系统升级", Level: "critical", Pinned: true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ann.ID != "ann-id-1" || ann.Status != api.StatusActive || ann.Level != api.LevelCritical {
		t.Fatalf("announcement = %+v", ann)
	}
	if len(sink.entries) != 1 || sink.entries[0].Action != "announcements.create" {
		t.Fatalf("audit entries = %+v", sink.entries)
	}
}

func TestCreateRejectsEmptyTitle(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	_, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "   "})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v; want ErrInvalidRequest", err)
	}
}

func TestUpdateAnnouncementMergesFields(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "旧标题"})

	updated, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title: strPtr("新标题"),
		Pinned: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "新标题" || !updated.Pinned {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestCloseAnnouncementTransitionsStatus(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})

	closed, err := f.Close(context.Background(), "admin-1", created.ID)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.Status != api.StatusClosed || closed.ClosedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
}

func TestUnknownAnnouncementReturnsNotFound(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	_, err := f.Update(context.Background(), "admin-1", "missing", api.UpdateAnnouncementInput{})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
}

func TestMarkReadDedupesIds(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	if err := f.MarkRead(context.Background(), "user-1", []string{"a", "a", "b", "  "}); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	reads := store.reads["user-1"]
	if len(reads) != 2 {
		t.Fatalf("reads = %v; want 2", reads)
	}
}

func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool   { return &v }
