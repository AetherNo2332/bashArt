package triage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
)

func fixedClock() time.Time { return time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC) }

type fakeStore struct {
	existing    api.Feedback
	found       bool
	getErr      error
	pageItems   []api.Feedback
	pageTotal   int64
	pageErr     error
	pageQuery   api.AdminFeedbackQuery
	update      api.HandlingUpdate
	updateErr   error
	deletedID   string
	deleteErr   error
	getCalls    int
	pageCalls   int
	updateCalls int
	deleteCalls int
}

func (f *fakeStore) Get(_ context.Context, id string) (api.Feedback, bool, error) {
	f.getCalls++
	if f.getErr != nil {
		return api.Feedback{}, false, f.getErr
	}
	if !f.found || f.existing.ID != id {
		return api.Feedback{}, false, nil
	}
	return f.existing, true, nil
}

func (f *fakeStore) Page(_ context.Context, query api.AdminFeedbackQuery) ([]api.Feedback, int64, error) {
	f.pageCalls++
	f.pageQuery = query
	return f.pageItems, f.pageTotal, f.pageErr
}

func (f *fakeStore) UpdateHandling(_ context.Context, update api.HandlingUpdate) (api.Feedback, error) {
	f.updateCalls++
	f.update = update
	if f.updateErr != nil {
		return api.Feedback{}, f.updateErr
	}
	return api.Feedback{
		ID: update.ID, UserID: f.existing.UserID, Title: f.existing.Title, Content: f.existing.Content,
		Kind: f.existing.Kind, Status: update.Status, AdminNote: update.AdminNote,
		Reply: update.Reply, RepliedAt: update.RepliedAt,
		HandledBy: update.HandledBy, HandledAt: &update.HandledAt, UpdatedAt: update.UpdatedAt,
	}, nil
}

func (f *fakeStore) Delete(_ context.Context, id string) error {
	f.deleteCalls++
	f.deletedID = id
	return f.deleteErr
}

func newTestTriage(t *testing.T, store *fakeStore) *T {
	t.Helper()
	axis, err := New(Deps{Store: store, Now: fixedClock})
	if err != nil {
		t.Fatalf("new triage: %v", err)
	}
	return axis
}

func TestHandle_StampsStatusNoteHandlerAndInstant(t *testing.T) {
	store := &fakeStore{existing: api.Feedback{ID: "fb-1", UserID: "u1", Title: "标题", Kind: api.KindBug, Status: api.StatusPending, AdminNote: "旧备注"}, found: true}
	axis := newTestTriage(t, store)

	note := "  已修复  "
	updated, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{
		Status: "RESOLVED", AdminNote: &note,
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if updated.Status != api.StatusResolved || updated.AdminNote != "已修复" || updated.HandledBy != "admin-1" {
		t.Fatalf("updated = %+v", updated)
	}
	if store.update.HandledAt != fixedClock() || store.update.UpdatedAt != fixedClock() {
		t.Fatalf("handling instant = %v, want the injected clock", store.update.HandledAt)
	}
	if updated.HandledAt == nil || !updated.HandledAt.Equal(fixedClock()) {
		t.Fatalf("handled_at = %v, want the injected clock", updated.HandledAt)
	}
}

func TestHandle_NilNoteKeepsTheStoredNote(t *testing.T) {
	store := &fakeStore{existing: api.Feedback{
		ID: "fb-1", UserID: "u1", Title: "标题", Kind: api.KindBug,
		Status: api.StatusProcessing, AdminNote: "历史备注",
	}, found: true}
	axis := newTestTriage(t, store)

	updated, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{Status: api.StatusClosed})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if updated.AdminNote != "历史备注" {
		t.Fatalf("admin_note = %q, want the stored note", updated.AdminNote)
	}
}

func TestHandle_MissingRowIsNotFoundAndWritesNothing(t *testing.T) {
	store := &fakeStore{}
	axis := newTestTriage(t, store)

	if _, err := axis.Handle(context.Background(), "admin-1", "fb-absent", api.HandleFeedbackInput{Status: api.StatusResolved}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if store.updateCalls != 0 {
		t.Fatalf("updateCalls = %d, want 0", store.updateCalls)
	}
}

func TestHandle_RefusesInvalidDecisionsBeforeTheStore(t *testing.T) {
	cases := map[string]struct {
		actor, id string
		input     api.HandleFeedbackInput
	}{
		"blank actor":    {"  ", "fb-1", api.HandleFeedbackInput{Status: api.StatusResolved}},
		"blank id":       {"admin-1", "  ", api.HandleFeedbackInput{Status: api.StatusResolved}},
		"unknown status": {"admin-1", "fb-1", api.HandleFeedbackInput{Status: "done"}},
	}
	for name, tc := range cases {
		store := &fakeStore{existing: api.Feedback{ID: "fb-1"}, found: true}
		axis := newTestTriage(t, store)
		if _, err := axis.Handle(context.Background(), tc.actor, tc.id, tc.input); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s: err = %v, want ErrInvalidRequest", name, err)
		}
		if store.getCalls != 0 || store.updateCalls != 0 {
			t.Fatalf("%s: getCalls=%d updateCalls=%d, want 0", name, store.getCalls, store.updateCalls)
		}
	}
}

func TestHandle_ReplyIsSeparateFromTheInternalNote(t *testing.T) {
	store := &fakeStore{existing: api.Feedback{
		ID: "fb-1", UserID: "u1", Title: "标题", Kind: api.KindBug,
		Status: api.StatusPending, AdminNote: "内部备注",
	}, found: true}
	axis := newTestTriage(t, store)

	reply := "  下一版修复  "
	updated, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{
		Status: api.StatusProcessing, Reply: &reply,
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	// The internal note survives untouched while the answer is written, and the
	// answer is stamped with the injected clock.
	if store.update.AdminNote != "内部备注" {
		t.Fatalf("admin_note = %q, want the stored note", store.update.AdminNote)
	}
	if updated.Reply != "下一版修复" {
		t.Fatalf("reply = %q, want the trimmed answer", updated.Reply)
	}
	if updated.RepliedAt == nil || !updated.RepliedAt.Equal(fixedClock()) {
		t.Fatalf("replied_at = %v, want the injected clock", updated.RepliedAt)
	}
}

func TestHandle_NilReplyKeepsTheStoredAnswer(t *testing.T) {
	stamped := fixedClock().Add(-time.Hour)
	store := &fakeStore{existing: api.Feedback{
		ID: "fb-1", UserID: "u1", Kind: api.KindBug, Status: api.StatusProcessing,
		Reply: "先前的答复", RepliedAt: &stamped,
	}, found: true}
	axis := newTestTriage(t, store)

	updated, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{Status: api.StatusResolved})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if updated.Reply != "先前的答复" {
		t.Fatalf("reply = %q, want the stored answer", updated.Reply)
	}
	if updated.RepliedAt == nil || !updated.RepliedAt.Equal(stamped) {
		t.Fatalf("replied_at = %v, want the original stamp %v", updated.RepliedAt, stamped)
	}
}

func TestHandle_EmptyReplyClearsTheAnswerAndItsStamp(t *testing.T) {
	stamped := fixedClock().Add(-time.Hour)
	store := &fakeStore{existing: api.Feedback{
		ID: "fb-1", UserID: "u1", Kind: api.KindBug, Status: api.StatusProcessing,
		Reply: "先前的答复", RepliedAt: &stamped,
	}, found: true}
	axis := newTestTriage(t, store)

	empty := ""
	updated, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{
		Status: api.StatusClosed, Reply: &empty,
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if updated.Reply != "" || updated.RepliedAt != nil {
		t.Fatalf("reply=%q replied_at=%v, want both cleared", updated.Reply, updated.RepliedAt)
	}
}

func TestHandle_RefusesAnOverlongReplyBeforeTheStore(t *testing.T) {
	store := &fakeStore{existing: api.Feedback{ID: "fb-1"}, found: true}
	axis := newTestTriage(t, store)

	reply := strings.Repeat("长", 2001)
	if _, err := axis.Handle(context.Background(), "admin-1", "fb-1", api.HandleFeedbackInput{
		Status: api.StatusResolved, Reply: &reply,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if store.getCalls != 0 || store.updateCalls != 0 {
		t.Fatalf("getCalls=%d updateCalls=%d, want 0", store.getCalls, store.updateCalls)
	}
}

func TestDelete_HardDeletesOneRow(t *testing.T) {
	store := &fakeStore{}
	axis := newTestTriage(t, store)

	if err := axis.Delete(context.Background(), "admin-1", " fb-1 "); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if store.deletedID != "fb-1" {
		t.Fatalf("deleted id = %q, want the trimmed id", store.deletedID)
	}
	if store.updateCalls != 0 {
		t.Fatalf("updateCalls = %d, want 0", store.updateCalls)
	}
}

func TestDelete_MissingRowIsNotFound(t *testing.T) {
	store := &fakeStore{deleteErr: api.ErrNotFound}
	axis := newTestTriage(t, store)

	if err := axis.Delete(context.Background(), "admin-1", "fb-absent"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestDelete_RefusesInvalidArgumentsBeforeTheStore(t *testing.T) {
	cases := map[string]struct{ actor, id string }{
		"blank actor": {"  ", "fb-1"},
		"blank id":    {"admin-1", "  "},
	}
	for name, tc := range cases {
		store := &fakeStore{}
		axis := newTestTriage(t, store)
		if err := axis.Delete(context.Background(), tc.actor, tc.id); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s: err = %v, want ErrInvalidRequest", name, err)
		}
		if store.deleteCalls != 0 {
			t.Fatalf("%s: deleteCalls = %d, want 0", name, store.deleteCalls)
		}
	}
}

func TestPage_NormalizesTheFilterAndClampsThePage(t *testing.T) {
	store := &fakeStore{pageTotal: 2}
	axis := newTestTriage(t, store)

	page, err := axis.Page(context.Background(), api.AdminFeedbackQuery{
		Page: -3, PageSize: 0, Status: " RESOLVED ", Kind: "Bug", Keyword: "  导出  ",
	})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if store.pageQuery.Status != api.StatusResolved || store.pageQuery.Kind != api.KindBug {
		t.Fatalf("query = %+v, want resolved/bug", store.pageQuery)
	}
	if store.pageQuery.Keyword != "导出" {
		t.Fatalf("keyword = %q, want the trimmed keyword", store.pageQuery.Keyword)
	}
	if store.pageQuery.Page != 1 || store.pageQuery.PageSize != api.DefaultPageSize {
		t.Fatalf("page = %d/%d, want 1/%d", store.pageQuery.Page, store.pageQuery.PageSize, api.DefaultPageSize)
	}
	if page.Total != 2 || page.Items == nil {
		t.Fatalf("page = %+v, want total 2 and an empty slice", page)
	}
}

func TestPage_RefusesAnUnknownFilter(t *testing.T) {
	store := &fakeStore{}
	axis := newTestTriage(t, store)

	if _, err := axis.Page(context.Background(), api.AdminFeedbackQuery{Status: "archived"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("status filter err = %v, want ErrInvalidRequest", err)
	}
	if _, err := axis.Page(context.Background(), api.AdminFeedbackQuery{Kind: "complaint"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("kind filter err = %v, want ErrInvalidRequest", err)
	}
	if store.pageCalls != 0 {
		t.Fatalf("pageCalls = %d, want 0", store.pageCalls)
	}
}
