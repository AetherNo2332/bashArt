package intake

import (
	"context"
	"errors"
	"strings"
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

type fakeSubjects struct {
	snapshot api.SubjectSnapshot
	err      error
	calls    int
}

func (f *fakeSubjects) Subject(_ context.Context, _ string) (api.SubjectSnapshot, error) {
	f.calls++
	return f.snapshot, f.err
}

type fakeAttachments struct {
	metas    map[string]api.AttachmentMeta
	err      error
	calls    int
	lastUser string
	lastIDs  []string
}

func (f *fakeAttachments) ByIDs(_ context.Context, userID string, ids []string) (map[string]api.AttachmentMeta, error) {
	f.calls++
	f.lastUser = userID
	f.lastIDs = append([]string(nil), ids...)
	return f.metas, f.err
}

func meta(id, kind string) api.AttachmentMeta {
	return api.AttachmentMeta{ResourceID: id, Kind: kind, SizeBytes: 1024}
}

func newTestIntake(t *testing.T, store *fakeStore) *T {
	t.Helper()
	return newTestIntakeWithSubjects(t, store, nil, nil)
}

func newTestIntakeWithSubjects(t *testing.T, store *fakeStore, subjects *fakeSubjects, lookup *fakeAttachments) *T {
	t.Helper()
	var subjectPort subjectReader
	if subjects != nil {
		subjectPort = subjects
	}
	var attachmentPort attachments
	if lookup != nil {
		attachmentPort = lookup
	}
	axis, err := New(Deps{
		Store:       store,
		Subjects:    subjectPort,
		Attachments: attachmentPort,
		Now:         fixedClock,
		NewID:       func() (string, error) { return "fb-new", nil },
	})
	if err != nil {
		t.Fatalf("new intake: %v", err)
	}
	return axis
}

func TestSubmit_StampsPendingOwnerKindAndAttachments(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{metas: map[string]api.AttachmentMeta{
		"res-1": meta("res-1", api.AttachmentKindImage),
		"res-2": meta("res-2", api.AttachmentKindVideo),
	}}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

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
	if lookup.calls != 1 || lookup.lastUser != "u1" {
		t.Fatalf("lookup = calls %d user %q, want 1/u1", lookup.calls, lookup.lastUser)
	}
	if !equalStrings(lookup.lastIDs, []string{"res-1", "res-2"}) {
		t.Fatalf("lookup ids = %v, want [res-1 res-2]", lookup.lastIDs)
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

func TestSubmit_FreezesTheResolvedSessionSnapshot(t *testing.T) {
	store := &fakeStore{}
	subjects := &fakeSubjects{snapshot: api.SubjectSnapshot{
		UserID: "u1", UserName: "alice", UserEmail: "alice@example.com",
	}}
	axis := newTestIntakeWithSubjects(t, store, subjects, nil)

	created, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{Title: "随便说说"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if created.UserName != "alice" || created.UserEmail != "alice@example.com" {
		t.Fatalf("snapshot = %q/%q, want alice/alice@example.com", created.UserName, created.UserEmail)
	}
	if store.created.UserName != "alice" || store.created.UserEmail != "alice@example.com" {
		t.Fatalf("stored snapshot = %+v", store.created)
	}
	if subjects.calls != 1 {
		t.Fatalf("subject lookups = %d, want 1", subjects.calls)
	}
}

func TestSubmit_ContactFallsBackToSnapshotFacts(t *testing.T) {
	cases := []struct {
		name     string
		contact  string
		snapshot api.SubjectSnapshot
		want     string
	}{
		{"blank contact falls back to email", "", api.SubjectSnapshot{UserName: "alice", UserEmail: "alice@example.com"}, "alice@example.com"},
		{"blank email falls back to username", "", api.SubjectSnapshot{UserName: "alice", UserEmail: ""}, "alice"},
		{"explicit contact wins", "telegram: alice", api.SubjectSnapshot{UserName: "alice", UserEmail: "alice@example.com"}, "telegram: alice"},
		{"blank everything stays blank", "", api.SubjectSnapshot{}, ""},
	}
	for _, tc := range cases {
		store := &fakeStore{}
		subjects := &fakeSubjects{snapshot: tc.snapshot}
		axis := newTestIntakeWithSubjects(t, store, subjects, nil)
		created, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
			Title: "标题", Contact: tc.contact,
		})
		if err != nil {
			t.Fatalf("%s: submit: %v", tc.name, err)
		}
		if created.Contact != tc.want {
			t.Fatalf("%s: contact = %q, want %q", tc.name, created.Contact, tc.want)
		}
	}
}

func TestSubmit_RejectsAnOverlongContact(t *testing.T) {
	store := &fakeStore{}
	axis := newTestIntake(t, store)
	overlong := strings.Repeat("界", 201)
	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", Contact: overlong,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("overlong contact err = %v, want ErrInvalidRequest", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_ClassifiesASnapshotReadFailure(t *testing.T) {
	store := &fakeStore{}
	subjects := &fakeSubjects{err: errors.New("directory unavailable")}
	axis := newTestIntakeWithSubjects(t, store, subjects, nil)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{Title: "标题"}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("snapshot failure err = %v, want ErrStoreUnavailable", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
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

func TestSubmit_FailsClosedWhenTheAttachmentLookupIsNotWired(t *testing.T) {
	store := &fakeStore{}
	axis := newTestIntake(t, store)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", AttachmentResourceIDs: []string{"res-1"},
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_RejectsAnAttachmentMissingFromTheLookup(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{metas: map[string]api.AttachmentMeta{
		"res-1": meta("res-1", api.AttachmentKindImage),
	}}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", AttachmentResourceIDs: []string{"res-1", "res-missing"},
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_RejectsANonAdmittedAttachmentKind(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{metas: map[string]api.AttachmentMeta{
		"res-1": meta("res-1", "model"),
	}}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", AttachmentResourceIDs: []string{"res-1"},
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_ClassifiesALookupNotFoundAsInvalidRequest(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{err: api.ErrNotFound}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", AttachmentResourceIDs: []string{"res-1"},
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_ClassifiesALookupReadFailureAsUnavailable(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{err: errors.New("connection reset")}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

	if _, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{
		Title: "标题", AttachmentResourceIDs: []string{"res-1"},
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if store.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", store.createCalls)
	}
}

func TestSubmit_EmptyAttachmentListDoesNotTouchTheLookup(t *testing.T) {
	store := &fakeStore{}
	lookup := &fakeAttachments{metas: map[string]api.AttachmentMeta{}}
	axis := newTestIntakeWithSubjects(t, store, nil, lookup)

	created, err := axis.Submit(context.Background(), "u1", api.SubmitFeedbackInput{Title: "标题"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if lookup.calls != 0 {
		t.Fatalf("lookup calls = %d, want 0", lookup.calls)
	}
	if len(created.AttachmentResourceIDs) != 0 {
		t.Fatalf("attachments = %v, want empty", created.AttachmentResourceIDs)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
