package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	_ "modernc.org/sqlite"
)

const testFeedbackDDL = `
CREATE TABLE IF NOT EXISTS user_feedbacks (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  category    TEXT NOT NULL DEFAULT 'other',
  title       TEXT NOT NULL,
  content     TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'open',
  admin_reply TEXT NOT NULL DEFAULT '',
  replied_by  TEXT NOT NULL DEFAULT '',
  replied_at  TEXT,
  archived_at TEXT,
  revision    INTEGER NOT NULL DEFAULT 1,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_feedbacks_user_created
  ON user_feedbacks (user_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_user_feedbacks_status_created
  ON user_feedbacks (status, category, created_at DESC, id DESC);
`

func fixedClock() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

func openSQLite(t *testing.T) *S {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if _, err := sqlDB.Exec(testFeedbackDDL); err != nil {
		t.Fatalf("apply ddl: %v", err)
	}
	handle, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s
}

func TestSQLite_FeedbackRoundTripAndFilters(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()

	first, err := s.Create(ctx, api.Feedback{
		ID: "fb-1", UserID: "user-1", Category: api.CategoryBug,
		Title: "100% crash _export_", Content: "Export fails", Status: api.StatusOpen,
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	if _, err := s.Create(ctx, api.Feedback{
		ID: "fb-2", UserID: "user-2", Category: api.CategoryBilling,
		Title: "Invoice", Content: "Need PDF invoice", Status: api.StatusOpen,
		Revision: 1, CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	}, nil); err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, ok, err := s.Get(ctx, first.ID)
	if err != nil || !ok {
		t.Fatalf("get = %+v ok=%v err=%v", got, ok, err)
	}
	if got.Title != first.Title || got.Revision != 1 || got.RepliedAt != nil || got.ArchivedAt != nil {
		t.Fatalf("unexpected row: %+v", got)
	}

	// Duplicate primary key reports ErrConflict via sqldb.IsUniqueViolation.
	if _, err := s.Create(ctx, first, nil); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate create = %v, want ErrConflict", err)
	}

	// ListMine isolates rows by user.
	mine, total, err := s.ListMine(ctx, "user-1", api.ListMineQuery{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(mine) != 1 || mine[0].ID != "fb-1" {
		t.Fatalf("list mine = %+v total=%d err=%v", mine, total, err)
	}

	// LIKE wildcards must be escaped and match literally.
	escaped, total, err := s.AdminList(ctx, api.AdminListQuery{Keyword: "100% crash", Page: 1, PageSize: 10})
	if err != nil || total != 1 || escaped[0].ID != "fb-1" {
		t.Fatalf("escaped keyword = %+v total=%d err=%v", escaped, total, err)
	}
	byContent, total, err := s.AdminList(ctx, api.AdminListQuery{Category: api.CategoryBilling, UserID: "user-2", Keyword: "PDF", Page: 1, PageSize: 10})
	if err != nil || total != 1 || byContent[0].ID != "fb-2" {
		t.Fatalf("admin filter = %+v total=%d err=%v", byContent, total, err)
	}
	empty, total, err := s.AdminList(ctx, api.AdminListQuery{Keyword: "no-match", Page: 1, PageSize: 10})
	if err != nil || total != 0 || empty == nil || len(empty) != 0 {
		t.Fatalf("empty list = %#v total=%d err=%v", empty, total, err)
	}
}

func TestSQLite_CompareAndSwapArchiveDeleteAndRollback(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedClock()

	created, err := s.Create(ctx, api.Feedback{
		ID: "fb-cas", UserID: "user-1", Category: api.CategoryFeature,
		Title: "Dark theme", Content: "Add dark mode", Status: api.StatusOpen,
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Wrong revision conflicts and leaves stored row untouched.
	repliedAt := now.Add(time.Minute)
	attempt := created
	attempt.Status = api.StatusInProgress
	attempt.AdminReply = "Accepted"
	attempt.RepliedBy = "admin-1"
	attempt.RepliedAt = &repliedAt
	attempt.Revision = 2
	attempt.UpdatedAt = repliedAt
	if _, err := s.Update(ctx, attempt, 2, nil); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale update = %v, want ErrConflict", err)
	}

	// Audit callback failure rolls back the update.
	boom := errors.New("audit failed")
	if _, err := s.Update(ctx, attempt, 1, func(tx.Tx) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("rollback err = %v, want %v", err, boom)
	}
	afterRollback, _, _ := s.Get(ctx, created.ID)
	if afterRollback.Revision != 1 || afterRollback.Status != api.StatusOpen {
		t.Fatalf("update leaked past rollback: %+v", afterRollback)
	}

	// Valid CAS update succeeds.
	updated, err := s.Update(ctx, attempt, 1, nil)
	if err != nil || updated.Revision != 2 || updated.RepliedAt == nil {
		t.Fatalf("update = %+v err=%v", updated, err)
	}

	// Archive at stale revision conflicts.
	if _, err := s.Archive(ctx, created.ID, now.Add(2*time.Minute), 1, nil); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale archive = %v, want ErrConflict", err)
	}

	// Archive at current revision succeeds; repeating at new revision is idempotent without firing then.
	thenCalls := 0
	archived, err := s.Archive(ctx, created.ID, now.Add(2*time.Minute), 2, func(tx.Tx) error {
		thenCalls++
		return nil
	})
	if err != nil || archived.Status != api.StatusArchived || archived.Revision != 3 || archived.ArchivedAt == nil || thenCalls != 1 {
		t.Fatalf("archive = %+v thenCalls=%d err=%v", archived, thenCalls, err)
	}
	again, err := s.Archive(ctx, created.ID, now.Add(3*time.Minute), 3, func(tx.Tx) error {
		thenCalls++
		return nil
	})
	if err != nil || again.Revision != 3 || thenCalls != 1 {
		t.Fatalf("repeat archive = %+v thenCalls=%d err=%v", again, thenCalls, err)
	}

	// Delete removes the row; missing ops return ErrNotFound.
	if err := s.Delete(ctx, created.ID, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.Delete(ctx, created.ID, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
	if _, err := s.Update(ctx, attempt, 1, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing update = %v, want ErrNotFound", err)
	}
	if _, err := s.Archive(ctx, created.ID, now, 1, nil); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing archive = %v, want ErrNotFound", err)
	}
}
