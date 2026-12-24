// Package contracttest exercises the announcements public contract against
// in-memory fakes for every port declared in api/deps.go. The fakes fit in this
// file is itself evidence the capability exposes ports, not a database handle.
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Deps aliases the capability dependency statement for consumers; root-level
// tests do not name api/deps.go directly.
type Deps = api.Deps

// Contract is the combined announcements surface the suite exercises.
type Contract interface {
	api.AnnouncementAdmin
	api.AnnouncementReader
	api.BannerAdmin
	api.BannerReader
}

// memoryAudit is the no-op governance sink.
type memoryAudit struct{}

func (memoryAudit) AppendTx(context.Context, tx.Tx, audit.Entry) error { return nil }

// memoryRefs is the in-memory assets reference ledger double.
type memoryRefs struct {
	resources map[string]api.ImageResource
	acquired  []acquireCall
	released  []string
}

type acquireCall struct {
	owner, ref, resourceID, kind string
}

func (m *memoryRefs) ResourceByID(_ context.Context, id string) (api.ImageResource, error) {
	res, ok := m.resources[id]
	if !ok {
		return api.ImageResource{}, api.ErrNotFound
	}
	return res, nil
}

func (m *memoryRefs) AcquireReference(_ context.Context, owner, ref, resourceID, kind string) error {
	m.acquired = append(m.acquired, acquireCall{owner: owner, ref: ref, resourceID: resourceID, kind: kind})
	return nil
}

func (m *memoryRefs) ReleaseReference(_ context.Context, _, ref string) error {
	m.released = append(m.released, ref)
	return nil
}

func (m *memoryRefs) ReferenceDetails(_ context.Context, _ string) ([]api.ImageReference, error) {
	return nil, nil
}

// memoryStore is the in-memory persistence double for both store seams.
type memoryStore struct {
	anns    map[string]api.Announcement
	banners map[string]api.BannerAnnouncement
	reads   map[string]map[string]time.Time
	now     time.Time
}

func newMemoryStore(now time.Time) *memoryStore {
	return &memoryStore{
		anns:    map[string]api.Announcement{},
		banners: map[string]api.BannerAnnouncement{},
		reads:   map[string]map[string]time.Time{},
		now:     now,
	}
}

func (s *memoryStore) Create(_ context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	s.anns[ann.ID] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *memoryStore) Update(_ context.Context, ann api.Announcement, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	current, ok := s.anns[ann.ID]
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if current.Revision != expectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	ann.Revision = expectedRevision + 1
	s.anns[ann.ID] = ann
	for _, reads := range s.reads {
		delete(reads, ann.ID)
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *memoryStore) Close(_ context.Context, id string, closedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	ann, ok := s.anns[id]
	if !ok {
		return api.Announcement{}, api.ErrNotFound
	}
	if ann.Revision != expectedRevision {
		return api.Announcement{}, api.ErrRevisionConflict
	}
	ann.Status = api.StatusClosed
	ann.ClosedAt = &closedAt
	ann.Revision++
	s.anns[id] = ann
	if then != nil {
		if err := then(nil); err != nil {
			return api.Announcement{}, err
		}
	}
	return ann, nil
}

func (s *memoryStore) Page(_ context.Context, query api.AdminAnnouncementQuery) ([]api.Announcement, int64, error) {
	rows := []api.Announcement{}
	keyword := strings.TrimSpace(query.Keyword)
	status := strings.TrimSpace(query.Status)
	for _, ann := range s.anns {
		if keyword != "" && !strings.Contains(ann.Title, keyword) {
			continue
		}
		if status != "" && ann.Status != status {
			continue
		}
		rows = append(rows, ann)
	}
	return rows, int64(len(rows)), nil
}

func (s *memoryStore) Feed(_ context.Context, userID string) ([]api.AnnouncementFeedItem, int64, error) {
	items := []api.AnnouncementFeedItem{}
	var unread int64
	readByUser := s.reads[userID]
	for _, ann := range s.anns {
		if ann.Status != api.StatusActive {
			continue
		}
		item := api.AnnouncementFeedItem{Announcement: ann}
		if at, ok := readByUser[ann.ID]; ok {
			item.ReadAt = &at
		} else {
			unread++
		}
		items = append(items, item)
	}
	return items, unread, nil
}

func (s *memoryStore) MarkRead(_ context.Context, userID string, ids []string, at time.Time) error {
	if s.reads[userID] == nil {
		s.reads[userID] = map[string]time.Time{}
	}
	for _, id := range ids {
		s.reads[userID][id] = at
	}
	return nil
}

func (s *memoryStore) GetAnnouncement(_ context.Context, id string) (api.Announcement, bool, error) {
	ann, ok := s.anns[id]
	return ann, ok, nil
}

func (s *memoryStore) CreateBanner(_ context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	s.banners[banner.ID] = banner
	if then != nil {
		if err := then(nil); err != nil {
			return api.BannerAnnouncement{}, err
		}
	}
	return banner, nil
}

func (s *memoryStore) UpdateBanner(_ context.Context, banner api.BannerAnnouncement, expectedRevision int64, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	current, ok := s.banners[banner.ID]
	if !ok {
		return api.BannerAnnouncement{}, api.ErrNotFound
	}
	if current.Revision != expectedRevision {
		return api.BannerAnnouncement{}, api.ErrRevisionConflict
	}
	banner.Revision = expectedRevision + 1
	s.banners[banner.ID] = banner
	if then != nil {
		if err := then(nil); err != nil {
			return api.BannerAnnouncement{}, err
		}
	}
	return banner, nil
}

func (s *memoryStore) DeleteBanner(_ context.Context, id string, then func(tx.Tx) error) error {
	delete(s.banners, id)
	if then != nil {
		return then(nil)
	}
	return nil
}

func (s *memoryStore) PageBanners(_ context.Context, query api.AdminBannerQuery) ([]api.BannerAnnouncement, int64, error) {
	rows := []api.BannerAnnouncement{}
	keyword := strings.TrimSpace(query.Keyword)
	status := strings.TrimSpace(query.Status)
	for _, banner := range s.banners {
		if keyword != "" && !strings.Contains(banner.Title, keyword) {
			continue
		}
		if status != "" && banner.Status != status {
			continue
		}
		rows = append(rows, banner)
	}
	return rows, int64(len(rows)), nil
}

func (s *memoryStore) ActiveBanners(_ context.Context, _ time.Time) ([]api.BannerAnnouncement, error) {
	rows := []api.BannerAnnouncement{}
	for _, banner := range s.banners {
		if banner.Status == api.BannerActive {
			rows = append(rows, banner)
		}
	}
	return rows, nil
}

func (s *memoryStore) GetBanner(_ context.Context, id string) (api.BannerAnnouncement, bool, error) {
	banner, ok := s.banners[id]
	return banner, ok, nil
}

// Run exercises the public announcements contract with positive and decisive
// negative cases. The caller supplies its module constructor, for example:
//
//	contracttest.Run(t, announcements.New)
func Run[T Contract](t *testing.T, newModule func(Deps) (T, error)) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	fixture := func() (*memoryStore, *memoryRefs, T) {
		t.Helper()
		store := newMemoryStore(now)
		refs := &memoryRefs{resources: map[string]api.ImageResource{
			"img-1": {ID: "img-1", Kind: api.AssetKindImage, Status: api.AssetStatusReady},
			"vid-1": {ID: "vid-1", Kind: "video", Status: api.AssetStatusReady},
		}}
		counter := 0
		mod, err := newModule(Deps{
			Announcements: store,
			Banners:       store,
			Audit:         memoryAudit{},
			References:    refs,
			Now:           func() time.Time { return now },
			NewID: func() (string, error) {
				counter++
				return fmt.Sprintf("id-%d", counter), nil
			},
		})
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		return store, refs, mod
	}

	t.Run("announcement_feed_unread_and_mark_read", func(t *testing.T) {
		_, _, mod := fixture()
		created, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{Title: "公告"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		feed, err := mod.Feed(ctx, "u1")
		if err != nil {
			t.Fatalf("feed: %v", err)
		}
		if feed.UnreadCount != 1 || len(feed.Items) != 1 {
			t.Fatalf("feed = %+v", feed)
		}
		if err := mod.MarkRead(ctx, "u1", []string{created.ID}); err != nil {
			t.Fatalf("mark read: %v", err)
		}
		feed, _ = mod.Feed(ctx, "u1")
		if feed.UnreadCount != 0 {
			t.Fatalf("unread after read = %d, want 0", feed.UnreadCount)
		}
		page, err := mod.PageAnnouncements(ctx, api.AdminAnnouncementQuery{})
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		if page.Total != 1 || page.Items[0].Level != api.LevelInfo {
			t.Fatalf("page = %+v", page)
		}
	})

	t.Run("republish_clears_read_marks", func(t *testing.T) {
		store, _, mod := fixture()
		created, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{Title: "公告"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if err := mod.MarkRead(ctx, "u1", []string{created.ID}); err != nil {
			t.Fatalf("mark read: %v", err)
		}
		updated, err := mod.UpdateAnnouncement(ctx, "admin-1", created.ID, api.UpdateAnnouncementInput{
			Title:            strPtr("重发公告"),
			ExpectedRevision: created.Revision,
		})
		if err != nil {
			t.Fatalf("republish: %v", err)
		}
		if updated.Status != api.StatusActive || updated.ClosedAt != nil {
			t.Fatalf("republished = %+v", updated)
		}
		feed, _ := mod.Feed(ctx, "u1")
		if feed.UnreadCount != 1 {
			t.Fatalf("unread after republish = %d, want 1", feed.UnreadCount)
		}
		if len(store.reads["u1"]) != 0 {
			t.Fatalf("read marks = %v, want cleared", store.reads["u1"])
		}
	})

	t.Run("unknown_level_and_overlong_title_rejected", func(t *testing.T) {
		_, _, mod := fixture()
		if _, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{
			Title: "公告", Level: "urgent",
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("unknown level = %v, want ErrInvalidRequest", err)
		}
		if _, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{
			Title: strings.Repeat("字", api.MaxTitleRunes+1),
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("overlong title = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("image_gate_records_acquire_and_rejects_bad_resource", func(t *testing.T) {
		_, refs, mod := fixture()
		if _, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{
			Title: "公告", ImageResourceID: "missing",
		}); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing resource = %v, want ErrNotFound", err)
		}
		if _, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{
			Title: "公告", ImageResourceID: "vid-1",
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("non-image = %v, want ErrInvalidRequest", err)
		}
		created, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{
			Title: "公告", ImageResourceID: "img-1",
		})
		if err != nil {
			t.Fatalf("create with image: %v", err)
		}
		if len(refs.acquired) != 1 {
			t.Fatalf("acquired = %+v", refs.acquired)
		}
		got := refs.acquired[0]
		if got.owner != api.AssetOwnerAnnouncement || got.ref != created.ID || got.resourceID != "img-1" || got.kind != api.AssetReferenceKindAnnouncement {
			t.Fatalf("acquired = %+v", got)
		}
	})

	t.Run("cas_rejects_stale_revision", func(t *testing.T) {
		_, _, mod := fixture()
		created, err := mod.CreateAnnouncement(ctx, "admin-1", api.CreateAnnouncementInput{Title: "公告"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, err := mod.UpdateAnnouncement(ctx, "admin-1", created.ID, api.UpdateAnnouncementInput{
			Title:            strPtr("改"),
			ExpectedRevision: created.Revision + 99,
		}); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale revision = %v, want ErrRevisionConflict", err)
		}
	})

	t.Run("banner_lifecycle_and_whitelist", func(t *testing.T) {
		_, _, mod := fixture()
		created, err := mod.CreateBanner(ctx, "admin-1", api.CreateBannerInput{
			Title: "横幅",
			TitleRuns: []api.BannerTitleRun{{
				Text: "上新", FontSize: 16, FontWeight: api.BannerWeightMedium,
				FontFamily: api.BannerFamilySans, Color: "#1a2b3c",
			}},
			Status: api.BannerActive,
		})
		if err != nil {
			t.Fatalf("create banner: %v", err)
		}
		active, err := mod.ActiveBanners(ctx)
		if err != nil {
			t.Fatalf("active banners: %v", err)
		}
		if len(active) != 1 {
			t.Fatalf("active = %+v", active)
		}

		if _, err := mod.CreateBanner(ctx, "admin-1", api.CreateBannerInput{
			Title: "横幅", NoticeType: "broadcast",
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("unknown notice type = %v, want ErrInvalidRequest", err)
		}
		if _, err := mod.CreateBanner(ctx, "admin-1", api.CreateBannerInput{
			Title: "横幅", Status: "scheduled",
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("unknown status = %v, want ErrInvalidRequest", err)
		}
		if _, err := mod.CreateBanner(ctx, "admin-1", api.CreateBannerInput{
			Title: "横幅", Link: "https://example.com/" + strings.Repeat("x", api.MaxBannerLinkRunes),
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("overlong link = %v, want ErrInvalidRequest", err)
		}
		end := now.Add(-time.Hour)
		if _, err := mod.CreateBanner(ctx, "admin-1", api.CreateBannerInput{
			Title: "横幅", StartsAt: &now, EndsAt: &end,
		}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("bad window = %v, want ErrInvalidRequest", err)
		}

		if err := mod.DeleteBanner(ctx, "admin-1", created.ID); err != nil {
			t.Fatalf("delete banner: %v", err)
		}
		active, _ = mod.ActiveBanners(ctx)
		if len(active) != 0 {
			t.Fatalf("active after delete = %+v", active)
		}
	})
}

func strPtr(v string) *string { return &v }
