package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	_ "modernc.org/sqlite"
)

func fixedClock() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }

func openSQLite(t *testing.T) (*S, *sql.DB) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.Apply(context.Background(), sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	handle, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, sqlDB
}

func TestSQLite_AnnouncementRoundTrip(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()

	first := api.Announcement{
		ID: "ann-1", Title: "首条公告", Content: "内容", Level: api.LevelInfo,
		Pinned: true, Status: api.StatusActive, CreatedBy: "admin-1", Revision: 1,
		PublishedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	created, err := s.Create(ctx, first, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID != "ann-1" {
		t.Fatalf("created = %+v", created)
	}

	second, err := s.Create(ctx, api.Announcement{
		ID: "ann-2", Title: "第二条", Content: "更多", Level: api.LevelWarning,
		Status: api.StatusActive, CreatedBy: "admin-1", Revision: 1,
		PublishedAt: now, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, ok, err := s.GetAnnouncement(ctx, "ann-1")
	if err != nil || !ok {
		t.Fatalf("get ann-1 = %v %v %v", got, ok, err)
	}
	if got.Title != "首条公告" || !got.Pinned {
		t.Fatalf("got = %+v", got)
	}
	if got.Revision != 1 {
		t.Fatalf("ann-1 revision = %d, want 1", got.Revision)
	}

	// Update bumps the persisted revision by one; the re-read must agree.
	first.Title = "更新标题"
	first.Revision = 2
	if _, err := s.Update(ctx, first, 1, nil); err != nil {
		t.Fatalf("update ann-1: %v", err)
	}
	got, ok, err = s.GetAnnouncement(ctx, "ann-1")
	if err != nil || !ok {
		t.Fatalf("get ann-1 after update = %v %v %v", got, ok, err)
	}
	if got.Revision != 2 {
		t.Fatalf("ann-1 revision after update = %d, want 2", got.Revision)
	}

	page, total, err := s.Page(ctx, api.AdminAnnouncementQuery{Page: 1, PageSize: 10})
	if err != nil || total != 2 || len(page) != 2 {
		t.Fatalf("page = %d rows, total %d, err %v", len(page), total, err)
	}

	// LIKE wildcards in the keyword are escaped and match literally rather than
	// acting as wildcards; an unescaped `%` here would match every row.
	if _, err := s.Create(ctx, api.Announcement{
		ID: "ann-3", Title: "100% off _special_", Content: "x", Level: api.LevelInfo,
		Status: api.StatusActive, CreatedBy: "admin-1", Revision: 1,
		PublishedAt: now, CreatedAt: now, UpdatedAt: now,
	}, nil); err != nil {
		t.Fatalf("create special: %v", err)
	}
	escaped, total, err := s.Page(ctx, api.AdminAnnouncementQuery{Keyword: "100% off", Page: 1, PageSize: 10})
	if err != nil || total != 1 || escaped[0].ID != "ann-3" {
		t.Fatalf("escaped keyword = %+v total=%d err=%v", escaped, total, err)
	}
	if _, err := s.Close(ctx, "ann-3", now, 1, nil); err != nil {
		t.Fatalf("close special: %v", err)
	}

	if err := s.MarkRead(ctx, "user-1", []string{"ann-1"}, now); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	items, unread, err := s.Feed(ctx, "user-1")
	if err != nil {
		t.Fatalf("feed: %v", err)
	}
	if len(items) != 2 || unread != 1 {
		t.Fatalf("feed items = %d, unread = %d", len(items), unread)
	}
	var markedRead bool
	for _, item := range items {
		if item.ID == "ann-1" {
			markedRead = item.ReadAt != nil
		}
	}
	if !markedRead {
		t.Fatalf("ann-1 should be marked read: %+v", items)
	}

	if _, err := s.Close(ctx, "ann-2", now, 1, nil); err != nil {
		t.Fatalf("close: %v", err)
	}
	closed, ok, err := s.GetAnnouncement(ctx, "ann-2")
	if err != nil || !ok || closed.Status != api.StatusClosed {
		t.Fatalf("closed = %+v ok=%v err=%v", closed, ok, err)
	}
	if closed.Revision != 2 {
		t.Fatalf("ann-2 revision after close = %d, want 2", closed.Revision)
	}
	_ = second
}

func TestSQLite_MissingRowReturnsNotFound(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()

	missing := api.Announcement{ID: "ghost", Title: "x", PublishedAt: now, CreatedAt: now, UpdatedAt: now}
	if _, err := s.Update(ctx, missing, 1, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing update err = %v, want ErrNotFound", err)
	}
	if _, err := s.Close(ctx, "ghost", now, 1, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing close err = %v, want ErrNotFound", err)
	}

	missingBanner := api.BannerAnnouncement{ID: "ghost", Title: "x", CreatedAt: now, UpdatedAt: now}
	if _, err := s.UpdateBanner(ctx, missingBanner, 1, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing banner update err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteBanner(ctx, "ghost", nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing banner delete err = %v, want ErrNotFound", err)
	}
}

func TestSQLite_BannerRoundTrip(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()
	start := now.Add(-time.Hour)
	end := now.Add(time.Hour)

	active, err := s.CreateBanner(ctx, api.BannerAnnouncement{
		ID: "ban-1", Title: "进行中横幅", NoticeType: api.NoticeNotice,
		Status: api.BannerActive, SortOrder: 1, StartsAt: &start, EndsAt: &end,
		CreatedBy: "admin-1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create banner: %v", err)
	}

	inactive, err := s.CreateBanner(ctx, api.BannerAnnouncement{
		ID: "ban-2", Title: "停用横幅", NoticeType: api.NoticeActivity,
		Status: api.BannerInactive, CreatedBy: "admin-1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create inactive banner: %v", err)
	}

	activeList, err := s.ActiveBanners(ctx, now)
	if err != nil {
		t.Fatalf("active banners: %v", err)
	}
	if len(activeList) != 1 || activeList[0].ID != active.ID {
		t.Fatalf("active = %+v", activeList)
	}
	if activeList[0].Revision != 1 {
		t.Fatalf("active banner revision = %d, want 1", activeList[0].Revision)
	}

	active.Title = "更新横幅标题"
	active.Revision = 2
	updated, err := s.UpdateBanner(ctx, active, 1, nil)
	if err != nil {
		t.Fatalf("update banner: %v", err)
	}
	if updated.Title != "更新横幅标题" {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated banner revision = %d, want 2", updated.Revision)
	}

	page, total, err := s.PageBanners(ctx, api.AdminBannerQuery{Page: 1, PageSize: 10})
	if err != nil || total != 2 || len(page) != 2 {
		t.Fatalf("banner page = %d rows, total %d, err %v", len(page), total, err)
	}

	// LIKE wildcards in the keyword are escaped and match literally rather than
	// acting as wildcards.
	if _, err := s.CreateBanner(ctx, api.BannerAnnouncement{
		ID: "ban-3", Title: "100% off _banner_", NoticeType: api.NoticeNotice,
		Status: api.BannerActive, SortOrder: 3, CreatedBy: "admin-1",
		CreatedAt: now, UpdatedAt: now,
	}, nil); err != nil {
		t.Fatalf("create special banner: %v", err)
	}
	escaped, total, err := s.PageBanners(ctx, api.AdminBannerQuery{Keyword: "100% off", Page: 1, PageSize: 10})
	if err != nil || total != 1 || escaped[0].ID != "ban-3" {
		t.Fatalf("escaped banner keyword = %+v total=%d err=%v", escaped, total, err)
	}
	if err := s.DeleteBanner(ctx, "ban-3", nil); err != nil {
		t.Fatalf("delete special banner: %v", err)
	}

	if err := s.DeleteBanner(ctx, inactive.ID, nil); err != nil {
		t.Fatalf("delete banner: %v", err)
	}
	page, total, err = s.PageBanners(ctx, api.AdminBannerQuery{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(page) != 1 {
		t.Fatalf("after delete page = %d rows, total %d", len(page), total)
	}
}

func TestSQLite_AnnouncementCompareAndSwap(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()
	created, err := s.Create(ctx, api.Announcement{
		ID: "ann-cas", Title: "初始标题", Content: "内容", Level: api.LevelInfo,
		Status: api.StatusActive, CreatedBy: "admin-1", Revision: 1,
		PublishedAt: now, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// A conditional update carrying the wrong expected revision matches no row
	// and must report a conflict without changing the stored winner.
	winner := created
	winner.Title = "胜者标题"
	winner.Revision = 2
	if _, err := s.Update(ctx, winner, 2, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale update err = %v, want ErrRevisionConflict", err)
	}
	updated, err := s.Update(ctx, winner, 1, nil)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated revision = %d, want 2", updated.Revision)
	}

	loser := updated
	loser.Title = "旧版本覆盖"
	loser.Revision = 2
	if _, err := s.Update(ctx, loser, 1, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("old revision update err = %v, want ErrRevisionConflict", err)
	}
	got, ok, err := s.GetAnnouncement(ctx, created.ID)
	if err != nil || !ok {
		t.Fatalf("get after conflict = %+v ok=%v err=%v", got, ok, err)
	}
	if got.Title != "胜者标题" || got.Revision != 2 {
		t.Fatalf("old revision overwrote winner: %+v", got)
	}

	// A stale close is a conflict and leaves the row active.
	if _, err := s.Close(ctx, created.ID, now, 1, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale close err = %v, want ErrRevisionConflict", err)
	}
	got, _, _ = s.GetAnnouncement(ctx, created.ID)
	if got.Status != api.StatusActive || got.Revision != 2 {
		t.Fatalf("stale close mutated row: %+v", got)
	}

	closed, err := s.Close(ctx, created.ID, now, 2, nil)
	if err != nil {
		t.Fatalf("close at current revision: %v", err)
	}
	if closed.Status != api.StatusClosed || closed.Revision != 3 || closed.ClosedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
	// Closing again at the now-current revision is idempotent and reports the
	// same revision; an older expected revision still conflicts.
	again, err := s.Close(ctx, created.ID, now, 3, nil)
	if err != nil {
		t.Fatalf("idempotent close: %v", err)
	}
	if again.Revision != 3 || again.Status != api.StatusClosed {
		t.Fatalf("idempotent close = %+v, want revision 3", again)
	}
	if _, err := s.Close(ctx, created.ID, now, 2, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale close after close err = %v, want ErrRevisionConflict", err)
	}
}

func TestSQLite_RepublishClearsReadMarks(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()
	created, err := s.Create(ctx, api.Announcement{
		ID: "ann-rp", Title: "公告", Level: api.LevelInfo, Status: api.StatusActive,
		CreatedBy: "admin-1", Revision: 1, PublishedAt: now, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := s.MarkRead(ctx, "user-1", []string{created.ID}, now); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	_, unread, err := s.Feed(ctx, "user-1")
	if err != nil {
		t.Fatalf("feed: %v", err)
	}
	if unread != 0 {
		t.Fatalf("unread = %d, want 0", unread)
	}

	created.Title = "重发"
	created.Status = api.StatusActive
	created.ClosedAt = nil
	created.PublishedAt = now
	created.Revision = 2
	if _, err := s.Update(ctx, created, 1, nil); err != nil {
		t.Fatalf("republish: %v", err)
	}

	_, unread, err = s.Feed(ctx, "user-1")
	if err != nil {
		t.Fatalf("feed after republish: %v", err)
	}
	if unread != 1 {
		t.Fatalf("unread after republish = %d, want 1", unread)
	}
	got, _, _ := s.GetAnnouncement(ctx, created.ID)
	if got.Status != api.StatusActive || got.ClosedAt != nil {
		t.Fatalf("republished = %+v", got)
	}
}

func TestSQLite_CorruptRunsDegradeToNil(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO banner_announcements (id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at, created_by, revision, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"ban-corrupt", "横幅", "{broken-json", api.NoticeNotice, "", api.BannerActive, 0, nil, nil, "admin-1", 1,
		sqldb.TimeText(now), sqldb.TimeText(now)); err != nil {
		t.Fatalf("insert corrupt runs: %v", err)
	}
	got, ok, err := s.GetBanner(ctx, "ban-corrupt")
	if err != nil || !ok {
		t.Fatalf("get = %+v ok=%v err=%v", got, ok, err)
	}
	if got.TitleRuns != nil {
		t.Fatalf("runs = %+v, want nil", got.TitleRuns)
	}
	active, err := s.ActiveBanners(ctx, now)
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(active) != 1 || active[0].TitleRuns != nil {
		t.Fatalf("active = %+v", active)
	}
}

func TestSQLite_BannerCompareAndSwap(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()
	created, err := s.CreateBanner(ctx, api.BannerAnnouncement{
		ID: "ban-cas", Title: "初始横幅", NoticeType: api.NoticeNotice,
		Status: api.BannerActive, CreatedBy: "admin-1", Revision: 1,
		CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create banner: %v", err)
	}

	winner := created
	winner.Title = "胜者横幅"
	winner.Revision = 2
	if _, err := s.UpdateBanner(ctx, winner, 2, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale banner update err = %v, want ErrRevisionConflict", err)
	}
	updated, err := s.UpdateBanner(ctx, winner, 1, nil)
	if err != nil {
		t.Fatalf("update banner: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated banner revision = %d, want 2", updated.Revision)
	}

	loser := updated
	loser.Title = "旧版本横幅"
	loser.Revision = 2
	if _, err := s.UpdateBanner(ctx, loser, 1, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("old revision banner update err = %v, want ErrRevisionConflict", err)
	}
	got, ok, err := s.GetBanner(ctx, created.ID)
	if err != nil || !ok {
		t.Fatalf("get banner after conflict = %+v ok=%v err=%v", got, ok, err)
	}
	if got.Title != "胜者横幅" || got.Revision != 2 {
		t.Fatalf("old revision overwrote banner winner: %+v", got)
	}
}
