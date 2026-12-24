package announcement

import (
	"context"
	"errors"
	"strings"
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

func (s *fakeAnnStore) Update(_ context.Context, ann api.Announcement, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	current, ok := s.anns[ann.ID]
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if current.Revision != expectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	s.anns[ann.ID] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *fakeAnnStore) Close(_ context.Context, id string, closedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	ann, ok := s.anns[id]
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if ann.Revision != expectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	ann.Status = api.StatusClosed
	ann.ClosedAt = &closedAt
	ann.Revision = nextRevision(ann.Revision)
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
	return newTestFacadeWithRefs(t, store, nil)
}

func newTestFacadeWithRefs(t *testing.T, store *fakeAnnStore, refs references) (*T, *fakeSink) {
	t.Helper()
	sink := &fakeSink{}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f, err := New(Deps{
		Store:      store,
		Audit:      sink,
		References: refs,
		Now:        func() time.Time { return now },
		NewID:      func() (string, error) { return "ann-id-1", nil },
	})
	if err != nil {
		t.Fatalf("new facade: %v", err)
	}
	return f, sink
}

type fakeReferences struct {
	resources map[string]api.ImageResource
	acquired  []acquireCall
	released  []string
	details   map[string][]api.ImageReference
}

type acquireCall struct {
	owner, ref, resourceID, kind string
}

func (f *fakeReferences) ResourceByID(_ context.Context, id string) (api.ImageResource, error) {
	res, ok := f.resources[id]
	if !ok {
		return api.ImageResource{}, api.ErrNotFound
	}
	return res, nil
}

func (f *fakeReferences) AcquireReference(_ context.Context, owner, ref, resourceID, kind string) error {
	f.acquired = append(f.acquired, acquireCall{owner: owner, ref: ref, resourceID: resourceID, kind: kind})
	return nil
}

func (f *fakeReferences) ReleaseReference(_ context.Context, owner, ref string) error {
	f.released = append(f.released, ref)
	return nil
}

func (f *fakeReferences) ReferenceDetails(_ context.Context, id string) ([]api.ImageReference, error) {
	return f.details[id], nil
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
		Title:            strPtr("新标题"),
		Pinned:           boolPtr(true),
		ExpectedRevision: created.Revision,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "新标题" || !updated.Pinned {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated revision = %d, want 2", updated.Revision)
	}
}

func TestCloseAnnouncementTransitionsStatus(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})

	closed, err := f.Close(context.Background(), "admin-1", created.ID, created.Revision)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.Status != api.StatusClosed || closed.ClosedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
	if closed.Revision != 2 {
		t.Fatalf("closed revision = %d, want 2", closed.Revision)
	}
}

func TestUnknownAnnouncementReturnsNotFound(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	_, err := f.Update(context.Background(), "admin-1", "missing", api.UpdateAnnouncementInput{ExpectedRevision: 1})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
	if _, err := f.Close(context.Background(), "admin-1", "missing", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("close err = %v; want ErrNotFound", err)
	}
}

func TestUpdateAnnouncementRejectsStaleRevision(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "旧标题"})

	first, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title:            strPtr("第一次更新"),
		ExpectedRevision: created.Revision,
	})
	if err != nil {
		t.Fatalf("first update: %v", err)
	}
	if first.Revision != 2 {
		t.Fatalf("first revision = %d, want 2", first.Revision)
	}

	_, err = f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title:            strPtr("旧版本覆盖"),
		ExpectedRevision: created.Revision,
	})
	if !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale update err = %v; want ErrRevisionConflict", err)
	}
	got, _, _ := store.GetAnnouncement(context.Background(), created.ID)
	if got.Title != "第一次更新" || got.Revision != 2 {
		t.Fatalf("stale update overwrote winner: %+v", got)
	}
}

func TestCloseAnnouncementRejectsStaleRevision(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})
	updated, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title:            strPtr("更新后的公告"),
		ExpectedRevision: created.Revision,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}

	if _, err := f.Close(context.Background(), "admin-1", created.ID, created.Revision); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale close err = %v; want ErrRevisionConflict", err)
	}
	got, _, _ := store.GetAnnouncement(context.Background(), created.ID)
	if got.Status != api.StatusActive || got.Revision != updated.Revision {
		t.Fatalf("stale close mutated row: %+v", got)
	}

	closed, err := f.Close(context.Background(), "admin-1", created.ID, updated.Revision)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.Status != api.StatusClosed || closed.Revision != updated.Revision+1 {
		t.Fatalf("closed = %+v", closed)
	}
	// Closing again with the now-current revision is idempotent and does not
	// bump the revision a second time.
	again, err := f.Close(context.Background(), "admin-1", created.ID, closed.Revision)
	if err != nil {
		t.Fatalf("idempotent close: %v", err)
	}
	if again.Revision != closed.Revision || again.Status != api.StatusClosed {
		t.Fatalf("idempotent close = %+v, want revision %d", again, closed.Revision)
	}
}

func TestAnnouncementWritesRequireExpectedRevision(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})

	if _, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title: strPtr("缺版本"),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("update without expected_revision err = %v; want ErrInvalidRequest", err)
	}
	if _, err := f.Close(context.Background(), "admin-1", created.ID, 0); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("close without expected_revision err = %v; want ErrInvalidRequest", err)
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

func TestCreateRejectsUnknownLevel(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	_, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "公告", Level: "urgent",
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v; want ErrInvalidRequest", err)
	}
}

func TestCreateRejectsOverlongFields(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	longTitle := strings.Repeat("字", api.MaxTitleRunes+1)
	longContent := strings.Repeat("字", api.MaxContentRunes+1)
	longImageID := strings.Repeat("x", api.MaxImageIDRunes+1)

	if _, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: longTitle}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("title err = %v; want ErrInvalidRequest", err)
	}
	if _, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告", Content: longContent}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("content err = %v; want ErrInvalidRequest", err)
	}
	if _, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告", ImageResourceID: longImageID}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("image id err = %v; want ErrInvalidRequest", err)
	}
}

func readyImage(id string) api.ImageResource {
	return api.ImageResource{ID: id, Kind: api.AssetKindImage, Status: api.AssetStatusReady}
}

func TestCreateAcquiresImageReference(t *testing.T) {
	refs := &fakeReferences{resources: map[string]api.ImageResource{"img-1": readyImage("img-1")}}
	f, _ := newTestFacadeWithRefs(t, newFakeAnnStore(), refs)

	ann, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "公告", ImageResourceID: "img-1",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(refs.acquired) != 1 {
		t.Fatalf("acquired = %+v", refs.acquired)
	}
	got := refs.acquired[0]
	if got.owner != api.AssetOwnerAnnouncement || got.ref != ann.ID || got.resourceID != "img-1" || got.kind != api.AssetReferenceKindAnnouncement {
		t.Fatalf("acquired = %+v", got)
	}
}

func TestCreateRejectsNonImageOrNotReady(t *testing.T) {
	cases := map[string]api.ImageResource{
		"video":  {ID: "v", Kind: "video", Status: api.AssetStatusReady},
		"upload": {ID: "u", Kind: api.AssetKindImage, Status: "uploading"},
	}
	for name, res := range cases {
		t.Run(name, func(t *testing.T) {
			refs := &fakeReferences{resources: map[string]api.ImageResource{res.ID: res}}
			f, _ := newTestFacadeWithRefs(t, newFakeAnnStore(), refs)
			_, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
				Title: "公告", ImageResourceID: res.ID,
			})
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("err = %v; want ErrInvalidRequest", err)
			}
		})
	}
}

func TestCreateRejectsMissingResource(t *testing.T) {
	refs := &fakeReferences{resources: map[string]api.ImageResource{}}
	f, _ := newTestFacadeWithRefs(t, newFakeAnnStore(), refs)
	_, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "公告", ImageResourceID: "missing",
	})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
}

func TestUpdateReleasesOldImageAndAcquiresNew(t *testing.T) {
	refs := &fakeReferences{resources: map[string]api.ImageResource{
		"img-a": readyImage("img-a"), "img-b": readyImage("img-b"),
	}}
	store := newFakeAnnStore()
	f, _ := newTestFacadeWithRefs(t, store, refs)
	created, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "公告", ImageResourceID: "img-a",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	updated, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		ImageResourceID:  strPtr("img-b"),
		ExpectedRevision: created.Revision,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(refs.released) != 1 || refs.released[0] != created.ID {
		t.Fatalf("released = %+v", refs.released)
	}
	if len(refs.acquired) != 2 || refs.acquired[1].resourceID != "img-b" || refs.acquired[1].ref != updated.ID {
		t.Fatalf("acquired = %+v", refs.acquired)
	}
}

func TestRepublishReopensClosedAnnouncement(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})
	closed, err := f.Close(context.Background(), "admin-1", created.ID, created.Revision)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.Status != api.StatusClosed || closed.ClosedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}

	updated, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Title:            strPtr("重发公告"),
		ExpectedRevision: closed.Revision,
	})
	if err != nil {
		t.Fatalf("republish: %v", err)
	}
	if updated.Status != api.StatusActive || updated.ClosedAt != nil {
		t.Fatalf("republished = %+v", updated)
	}
}

func TestUpdateRejectsUnknownLevel(t *testing.T) {
	store := newFakeAnnStore()
	f, _ := newTestFacade(t, store)
	created, _ := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{Title: "公告"})
	_, err := f.Update(context.Background(), "admin-1", created.ID, api.UpdateAnnouncementInput{
		Level:            strPtr("urgent"),
		ExpectedRevision: created.Revision,
	})
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v; want ErrInvalidRequest", err)
	}
}

func TestCreateRejectsImageWithoutLedger(t *testing.T) {
	f, _ := newTestFacade(t, newFakeAnnStore())
	_, err := f.Create(context.Background(), "admin-1", api.CreateAnnouncementInput{
		Title: "公告", ImageResourceID: "img-1",
	})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v; want ErrStoreUnavailable", err)
	}
}

func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }
