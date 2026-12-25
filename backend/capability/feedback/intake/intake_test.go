package intake

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
)

func fixedClock() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) }

type fakeStore struct {
	created     api.Feedback
	createErr   error
	pageItems   []api.Feedback
	pageTotal   int64
	pageErr     error
	pageUser    string
	pageNumber  int
	pageSize    int
	createCalls int
	pageCalls   int
}

func (f *fakeStore) Create(_ context.Context, feedback api.Feedback) (api.Feedback, error) {
	f.createCalls++
	f.created = feedback
	return feedback, f.createErr
}

func (f *fakeStore) PageByUser(_ context.Context, userID string, page, pageSize int) ([]api.Feedback, int64, error) {
	f.pageCalls++
	f.pageUser, f.pageNumber, f.pageSize = userID, page, pageSize
	return f.pageItems, f.pageTotal, f.pageErr
}

func newTestIntake(t *testing.T, store *fakeStore) *T {
	t.Helper()
	axis, err := New(Deps{
		Store: store,
		Now:   fixedClock,
		NewID: func() (string, error) { return "fb-new", nil },
	})
	if err != nil {
		t.Fatalf("new intake: %v", err)
	}
	return axis
}

func TestSubmit_StampsPendingOwnerKindAndAttachments(t *testing.T) {
	store := &fakeStore{}
	axis := newTestIntake(t, store)

	created, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title:                 "  导出失败  ",
		Content:               "点了没反应",
		Kind:                  "BUG",
		AttachmentResourceIDs: []string{"res-1", " ", "res-1", "res-2"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if created.ID != "fb-new" || created.UserID != "u1" {
		t.Fatalf("created = %+v", created)
	}
	if created.Title != "导出失败" {
		t.Fatalf("title = %q, want trimmed", created.Title)
	}
	if created.Kind != api.KindBug || created.Status != api.StatusPending {
		t.Fatalf("kind/status = %q/%q, want bug/pending", created.Kind, created.Status)
	}
	if len(created.AttachmentResourceIDs) != 2 ||
		created.AttachmentResourceIDs[0] != "res-1" || created.AttachmentResourceIDs[1] != "res-2" {
		t.Fatalf("attachments = %v, want deduplicated [res-1 res-2]", created.AttachmentResourceIDs)
	}
	if !created.CreatedAt.Equal(fixedClock()) || !created.UpdatedAt.Equal(fixedClock()) {
		t.Fatalf("timestamps = %v/%v, want the injected clock", created.CreatedAt, created.UpdatedAt)
	}
}

func TestSubmit_DefaultsAnEmptyKindToOther(t *testing.T) {
	store := &fakeStore{}
	axis := newTestIntake(t, store)

	created, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{Title: "随便说说"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if created.Kind != api.KindOther {
		t.Fatalf("kind = %q, want other", created.Kind)
	}
}

func TestSubmit_RefusesInvalidPayloadsBeforeTheStore(t *testing.T) {
	cases := map[string]api.SubmitFeedbackInput{
		"empty title":    {Title: "   "},
		"unknown kind":   {Title: "标题", Kind: "complaint"},
		"too many files": {Title: "标题", AttachmentResourceIDs: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}},
	}
	for name, input := range cases {
		store := &fakeStore{}
		axis := newTestIntake(t, store)
		if _, err := axis.Submit(context.Background(), "u1", input); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s: err = %v, want ErrInvalidRequest", name, err)
		}
		if store.createCalls != 0 {
			t.Fatalf("%s: createCalls = %d, want 0", name, store.createCalls)
		}
	}

	store := &fakeStore{}
	axis := newTestIntake(t, store)
	if _, err := axis.Submit(context.Background(), "  ", api.SubmitFeedbackInput{Title: "标题"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank owner err = %v, want ErrInvalidRequest", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("blank owner reached the store")
	}
}

func TestMine_ScopesToTheOwnerAndClampsThePage(t *testing.T) {
	store := &fakeStore{pageTotal: 3}
	axis := newTestIntake(t, store)

	page, err := axis.Mine(context.Background(), "u1", api.MyFeedbackQuery{Page: 0, PageSize: 500})
	if err != nil {
		t.Fatalf("mine: %v", err)
	}
	if store.pageUser != "u1" {
		t.Fatalf("page owner = %q, want u1", store.pageUser)
	}
	if store.pageNumber != 1 || store.pageSize != api.MaxPageSize {
		t.Fatalf("page = %d/%d, want 1/%d", store.pageNumber, store.pageSize, api.MaxPageSize)
	}
	if page.Page != 1 || page.PageSize != api.MaxPageSize || page.Total != 3 {
		t.Fatalf("page result = %+v", page)
	}
	if page.Items == nil {
		t.Fatal("page items must be an empty slice, not nil")
	}
}

func TestMine_ClassifiesAStoreFailureAsUnavailable(t *testing.T) {
	store := &fakeStore{pageErr: errors.New("connection reset")}
	axis := newTestIntake(t, store)

	if _, err := axis.Mine(context.Background(), "u1", api.MyFeedbackQuery{Page: 1, PageSize: 20}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
}
