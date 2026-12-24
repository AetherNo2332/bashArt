package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	_ "modernc.org/sqlite"
)

func fixedClock() time.Time { return time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC) }

func openSQLiteStore(t *testing.T) *S {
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
	return s
}

func seedFeedback(t *testing.T, s *S, id, userID, kind, status string, minute int) api.Feedback {
	t.Helper()
	at := fixedClock().Add(time.Duration(minute) * time.Minute)
	feedback := api.Feedback{
		ID: id, UserID: userID, Title: "标题 " + id, Content: "正文 " + id,
		Kind: kind, Status: status, CreatedAt: at, UpdatedAt: at,
	}
	created, err := s.Create(context.Background(), feedback)
	if err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
	return created
}

func TestSQLite_FeedbackRoundTripKeepsAttachments(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	created, err := s.Create(ctx, api.Feedback{
		ID: "fb-1", UserID: "u1", Title: "导出失败", Content: "点了没反应",
		Kind: api.KindBug, Status: api.StatusPending,
		AttachmentResourceIDs: []string{"res-a", "res-b"},
		CreatedAt:             at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID != "fb-1" {
		t.Fatalf("created = %+v", created)
	}

	got, ok, err := s.Get(ctx, "fb-1")
	if err != nil || !ok {
		t.Fatalf("get fb-1 = %+v ok=%v err=%v", got, ok, err)
	}
	if got.UserID != "u1" || got.Kind != api.KindBug || got.Status != api.StatusPending {
		t.Fatalf("got = %+v", got)
	}
	if len(got.AttachmentResourceIDs) != 2 || got.AttachmentResourceIDs[0] != "res-a" {
		t.Fatalf("attachments = %v, want [res-a res-b]", got.AttachmentResourceIDs)
	}
	if !got.CreatedAt.Equal(at) {
		t.Fatalf("created_at = %v, want %v", got.CreatedAt, at)
	}
	if got.HandledAt != nil {
		t.Fatalf("handled_at = %v, want nil", got.HandledAt)
	}

	// A row without attachments reads back as an empty list, not nil-shaped
	// garbage.
	seedFeedback(t, s, "fb-plain", "u1", api.KindOther, api.StatusPending, 1)
	plain, ok, err := s.Get(ctx, "fb-plain")
	if err != nil || !ok {
		t.Fatalf("get fb-plain = %+v ok=%v err=%v", plain, ok, err)
	}
	if len(plain.AttachmentResourceIDs) != 0 {
		t.Fatalf("plain attachments = %v, want empty", plain.AttachmentResourceIDs)
	}

	missing, ok, err := s.Get(ctx, "fb-absent")
	if err != nil || ok {
		t.Fatalf("get absent = %+v ok=%v err=%v, want ok=false", missing, ok, err)
	}
}

func TestSQLite_PageByUserIsPagedAndOwnerScoped(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	seedFeedback(t, s, "fb-1", "u1", api.KindBug, api.StatusPending, 1)
	seedFeedback(t, s, "fb-2", "u1", api.KindFeature, api.StatusPending, 2)
	seedFeedback(t, s, "fb-3", "u1", api.KindOther, api.StatusResolved, 3)
	seedFeedback(t, s, "fb-other", "u2", api.KindBug, api.StatusPending, 4)

	first, total, err := s.PageByUser(ctx, "u1", 1, 2)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(first) != 2 || first[0].ID != "fb-3" || first[1].ID != "fb-2" {
		t.Fatalf("page 1 items = %v, want fb-3 fb-2 (newest first)", idsOf(first))
	}

	second, total, err := s.PageByUser(ctx, "u1", 2, 2)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if total != 3 || len(second) != 1 || second[0].ID != "fb-1" {
		t.Fatalf("page 2 = %v total=%d, want single fb-1", idsOf(second), total)
	}

	// The other owner never leaks into u1's page.
	for _, item := range first {
		if item.UserID != "u1" {
			t.Fatalf("page item %s belongs to %s, want u1", item.ID, item.UserID)
		}
	}
}

func TestSQLite_PageFiltersByStatusAndKind(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	seedFeedback(t, s, "fb-1", "u1", api.KindBug, api.StatusPending, 1)
	seedFeedback(t, s, "fb-2", "u2", api.KindBug, api.StatusResolved, 2)
	seedFeedback(t, s, "fb-3", "u3", api.KindFeature, api.StatusPending, 3)

	bugs, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Kind: api.KindBug})
	if err != nil {
		t.Fatalf("page by kind: %v", err)
	}
	if total != 2 || len(bugs) != 2 {
		t.Fatalf("kind=bug total=%d items=%v, want 2", total, idsOf(bugs))
	}

	pending, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Status: api.StatusPending})
	if err != nil {
		t.Fatalf("page by status: %v", err)
	}
	if total != 2 || len(pending) != 2 || pending[0].ID != "fb-3" {
		t.Fatalf("status=pending total=%d items=%v, want fb-3 fb-1", total, idsOf(pending))
	}

	both, total, err := s.Page(ctx, api.AdminFeedbackQuery{
		Page: 1, PageSize: 10, Status: api.StatusPending, Kind: api.KindBug,
	})
	if err != nil {
		t.Fatalf("page by status+kind: %v", err)
	}
	if total != 1 || len(both) != 1 || both[0].ID != "fb-1" {
		t.Fatalf("status=pending kind=bug total=%d items=%v, want fb-1", total, idsOf(both))
	}

	empty, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Status: api.StatusClosed})
	if err != nil {
		t.Fatalf("page with no match: %v", err)
	}
	if total != 0 || len(empty) != 0 {
		t.Fatalf("status=closed total=%d items=%v, want empty", total, idsOf(empty))
	}
}

func TestSQLite_UpdateHandlingStampsHandlerAndNote(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	seedFeedback(t, s, "fb-1", "u1", api.KindBug, api.StatusPending, 1)

	handledAt := fixedClock().Add(time.Hour)
	updated, err := s.UpdateHandling(ctx, api.HandlingUpdate{
		ID: "fb-1", Status: api.StatusResolved, AdminNote: "已修复",
		HandledBy: "admin-1", HandledAt: handledAt, UpdatedAt: handledAt,
	})
	if err != nil {
		t.Fatalf("update handling: %v", err)
	}
	if updated.Status != api.StatusResolved || updated.AdminNote != "已修复" || updated.HandledBy != "admin-1" {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.HandledAt == nil || !updated.HandledAt.Equal(handledAt) {
		t.Fatalf("handled_at = %v, want %v", updated.HandledAt, handledAt)
	}

	// The submitted fields are untouched by a triage write.
	if updated.Title != "标题 fb-1" || updated.Kind != api.KindBug || updated.UserID != "u1" {
		t.Fatalf("submitted fields drifted: %+v", updated)
	}

	if _, err := s.UpdateHandling(ctx, api.HandlingUpdate{
		ID: "fb-absent", Status: api.StatusClosed, HandledBy: "admin-1",
		HandledAt: handledAt, UpdatedAt: handledAt,
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("update absent row err = %v, want ErrNotFound", err)
	}
}

func TestSQLite_ResourceReferencedMatchesExactAttachmentID(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	if _, err := s.Create(ctx, api.Feedback{
		ID: "fb-attached", UserID: "u1", Title: "带图", Kind: api.KindOther, Status: api.StatusPending,
		AttachmentResourceIDs: []string{"res-123"}, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatalf("create attached: %v", err)
	}
	seedFeedback(t, s, "fb-plain", "u2", api.KindOther, api.StatusPending, 1)

	referenced, err := s.ResourceReferenced(ctx, "res-123")
	if err != nil {
		t.Fatalf("reference check: %v", err)
	}
	if !referenced {
		t.Fatal("res-123 must be reported as referenced")
	}

	// A prefix of a stored id is not a reference (the JSON array is compared
	// exactly, the LIKE probe is only a prefilter).
	referenced, err = s.ResourceReferenced(ctx, "res-12")
	if err != nil {
		t.Fatalf("reference check prefix: %v", err)
	}
	if referenced {
		t.Fatal("res-12 must not match res-123")
	}

	referenced, err = s.ResourceReferenced(ctx, "res-unknown")
	if err != nil {
		t.Fatalf("reference check unknown: %v", err)
	}
	if referenced {
		t.Fatal("res-unknown must not be referenced")
	}
}

func TestSQLite_PageFiltersByKeyword(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	seed := func(id, title, content, status string, minute int) {
		t.Helper()
		if _, err := s.Create(ctx, api.Feedback{
			ID: id, UserID: "u1", Title: title, Content: content,
			Kind: api.KindBug, Status: status,
			CreatedAt: at.Add(time.Duration(minute) * time.Minute),
			UpdatedAt: at.Add(time.Duration(minute) * time.Minute),
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	seed("fb-1", "导出失败", "点了没反应", api.StatusPending, 1)
	seed("fb-2", "加载很慢", "导出按钮也慢", api.StatusResolved, 2)
	seed("fb-3", "100% 卡住", "进度停在 100%", api.StatusPending, 3)

	// The keyword matches title and content.
	titleMatch, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Keyword: "导出"})
	if err != nil {
		t.Fatalf("page by keyword: %v", err)
	}
	if total != 2 || len(titleMatch) != 2 || titleMatch[0].ID != "fb-2" {
		t.Fatalf("keyword=导出 total=%d items=%v, want fb-2 fb-1", total, idsOf(titleMatch))
	}

	// The keyword combines with the status filter.
	combined, total, err := s.Page(ctx, api.AdminFeedbackQuery{
		Page: 1, PageSize: 10, Keyword: "导出", Status: api.StatusPending,
	})
	if err != nil {
		t.Fatalf("page by keyword+status: %v", err)
	}
	if total != 1 || len(combined) != 1 || combined[0].ID != "fb-1" {
		t.Fatalf("keyword=导出 status=pending total=%d items=%v, want fb-1", total, idsOf(combined))
	}

	// The LIKE wildcards in the keyword are matched literally, not as wildcards.
	literal, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Keyword: "100%"})
	if err != nil {
		t.Fatalf("page by literal wildcard: %v", err)
	}
	if total != 1 || len(literal) != 1 || literal[0].ID != "fb-3" {
		t.Fatalf("keyword=100%% total=%d items=%v, want only fb-3", total, idsOf(literal))
	}

	// An empty keyword is not a filter at all.
	all, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Keyword: "   "})
	if err != nil {
		t.Fatalf("page with a blank keyword: %v", err)
	}
	if total != 3 || len(all) != 3 {
		t.Fatalf("blank keyword total=%d items=%v, want every row", total, idsOf(all))
	}
}

func TestSQLite_RoundTripKeepsSnapshotAndContact(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	if _, err := s.Create(ctx, api.Feedback{
		ID: "fb-snap", UserID: "u1", UserName: "alice", UserEmail: "alice@example.com",
		Title: "导出失败", Content: "点了没反应", Contact: "telegram: alice",
		Kind: api.KindBug, Status: api.StatusPending, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, ok, err := s.Get(ctx, "fb-snap")
	if err != nil || !ok {
		t.Fatalf("get = %+v ok=%v err=%v", got, ok, err)
	}
	if got.UserName != "alice" || got.UserEmail != "alice@example.com" || got.Contact != "telegram: alice" {
		t.Fatalf("snapshot/contact round-trip = %q/%q/%q", got.UserName, got.UserEmail, got.Contact)
	}
}

func TestSQLite_KeywordMatchesContact(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	seed := func(id, title, content, contact string, minute int) {
		t.Helper()
		if _, err := s.Create(ctx, api.Feedback{
			ID: id, UserID: "u1", Title: title, Content: content, Contact: contact,
			Kind: api.KindBug, Status: api.StatusPending,
			CreatedAt: at.Add(time.Duration(minute) * time.Minute),
			UpdatedAt: at.Add(time.Duration(minute) * time.Minute),
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	seed("fb-1", "导出失败", "点了没反应", "telegram: alice", 1)
	seed("fb-2", "加载很慢", "导出按钮也慢", " ", 2)

	// A keyword that appears only in the contact still matches the row.
	matches, total, err := s.Page(ctx, api.AdminFeedbackQuery{Page: 1, PageSize: 10, Keyword: "telegram"})
	if err != nil {
		t.Fatalf("page by contact keyword: %v", err)
	}
	if total != 1 || len(matches) != 1 || matches[0].ID != "fb-1" {
		t.Fatalf("keyword=telegram total=%d items=%v, want fb-1", total, idsOf(matches))
	}
}

func TestSQLite_UpdateHandlingWritesAndClearsTheReply(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	seedFeedback(t, s, "fb-1", "u1", api.KindBug, api.StatusPending, 1)

	stamped := fixedClock().Add(2 * time.Hour)
	updated, err := s.UpdateHandling(ctx, api.HandlingUpdate{
		ID: "fb-1", Status: api.StatusProcessing, AdminNote: "内部备注",
		Reply: "下一版修复", RepliedAt: &stamped,
		HandledBy: "admin-1", HandledAt: stamped, UpdatedAt: stamped,
	})
	if err != nil {
		t.Fatalf("update handling: %v", err)
	}
	if updated.Reply != "下一版修复" || updated.AdminNote != "内部备注" {
		t.Fatalf("updated = %+v, want the answer and the note side by side", updated)
	}
	if updated.RepliedAt == nil || !updated.RepliedAt.Equal(stamped) {
		t.Fatalf("replied_at = %v, want %v", updated.RepliedAt, stamped)
	}

	// Clearing the answer clears the stamp with it; the internal note survives.
	cleared, err := s.UpdateHandling(ctx, api.HandlingUpdate{
		ID: "fb-1", Status: api.StatusClosed, AdminNote: "内部备注",
		HandledBy: "admin-1", HandledAt: stamped, UpdatedAt: stamped,
	})
	if err != nil {
		t.Fatalf("clear reply: %v", err)
	}
	if cleared.Reply != "" || cleared.RepliedAt != nil {
		t.Fatalf("reply=%q replied_at=%v, want both cleared", cleared.Reply, cleared.RepliedAt)
	}
	if cleared.AdminNote != "内部备注" {
		t.Fatalf("admin_note = %q, want the internal note untouched", cleared.AdminNote)
	}
}

func TestSQLite_DeleteRemovesTheRowAndItsReference(t *testing.T) {
	s := openSQLiteStore(t)
	ctx := context.Background()
	at := fixedClock()
	if _, err := s.Create(ctx, api.Feedback{
		ID: "fb-attached", UserID: "u1", Title: "带图", Kind: api.KindOther, Status: api.StatusPending,
		AttachmentResourceIDs: []string{"res-gone"}, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatalf("create attached: %v", err)
	}

	if err := s.Delete(ctx, "fb-attached"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, err := s.Get(ctx, "fb-attached"); err != nil || ok {
		t.Fatalf("get after delete ok=%v err=%v, want ok=false", ok, err)
	}

	// The row is the only thing that named the attachment, so the delete
	// arbitration now sees the resource as free.
	referenced, err := s.ResourceReferenced(ctx, "res-gone")
	if err != nil {
		t.Fatalf("reference check: %v", err)
	}
	if referenced {
		t.Fatal("res-gone must not be referenced after the feedback row is deleted")
	}

	if err := s.Delete(ctx, "fb-attached"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("delete absent row err = %v, want ErrNotFound", err)
	}
}

func idsOf(items []api.Feedback) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}
