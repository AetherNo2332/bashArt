package admin

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
)

type fakeReader struct {
	calls  int
	userID string
	query  api.TaskListQuery
	page   api.TaskListPage
	err    error

	counts      api.AdminTaskCounts
	countsCalls int
	queueCalls  int
	queueQuery  api.AdminQueueQuery
}

func (f *fakeReader) ListTasks(_ context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error) {
	f.calls++
	f.userID = userID
	f.query = query
	return f.page, f.err
}

func (f *fakeReader) AdminTaskCounts(_ context.Context) (api.AdminTaskCounts, error) {
	f.countsCalls++
	return f.counts, f.err
}

func (f *fakeReader) ListQueuedTasks(_ context.Context, query api.AdminQueueQuery) (api.TaskListPage, error) {
	f.queueCalls++
	f.queueQuery = query
	return f.page, f.err
}

func TestNewRequiresReader(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted a nil Reader")
	}
	if _, err := New(Deps{Reader: &fakeReader{}}); err != nil {
		t.Fatalf("New rejected valid deps: %v", err)
	}
}

func TestTasksNormalizesAdminQuery(t *testing.T) {
	cases := []struct {
		name  string
		query api.AdminTaskQuery
		want  api.TaskListQuery
	}{
		{"defaults", api.AdminTaskQuery{}, api.TaskListQuery{Page: 1, PageSize: api.DefaultTaskPageSize}},
		{"status", api.AdminTaskQuery{Status: "failed"}, api.TaskListQuery{Status: "failed", Page: 1, PageSize: api.DefaultTaskPageSize}},
		{"explicit", api.AdminTaskQuery{Status: "running", Page: 3, PageSize: 7}, api.TaskListQuery{Status: "running", Page: 3, PageSize: 7}},
		{"max_page_size", api.AdminTaskQuery{PageSize: api.MaxTaskPageSize}, api.TaskListQuery{Page: 1, PageSize: api.MaxTaskPageSize}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeReader{page: api.TaskListPage{Items: []api.TaskListItem{}, Total: 0}}
			svc, err := New(Deps{Reader: fake})
			if err != nil {
				t.Fatal(err)
			}
			page, err := svc.Tasks(context.Background(), "user-1", tc.query)
			if err != nil {
				t.Fatalf("Tasks: %v", err)
			}
			if fake.calls != 1 || fake.userID != "user-1" {
				t.Fatalf("reader call = %d user = %q", fake.calls, fake.userID)
			}
			if fake.query != tc.want {
				t.Fatalf("query = %+v, want %+v", fake.query, tc.want)
			}
			if page.Page != tc.want.Page || page.PageSize != tc.want.PageSize {
				t.Fatalf("page = %+v, want paging %d/%d", page, tc.want.Page, tc.want.PageSize)
			}
		})
	}
}

func TestTasksRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name   string
		userID string
		query  api.AdminTaskQuery
	}{
		{"empty_user", "", api.AdminTaskQuery{}},
		{"blank_user", "   ", api.AdminTaskQuery{}},
		{"bad_status", "user-1", api.AdminTaskQuery{Status: "pending"}},
		{"negative_page", "user-1", api.AdminTaskQuery{Page: -1}},
		{"negative_page_size", "user-1", api.AdminTaskQuery{PageSize: -1}},
		{"oversize_page_size", "user-1", api.AdminTaskQuery{PageSize: api.MaxTaskPageSize + 1}},
		{"overflow_page", "user-1", api.AdminTaskQuery{Page: int(^uint(0) >> 1), PageSize: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeReader{}
			svc, err := New(Deps{Reader: fake})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Tasks(context.Background(), tc.userID, tc.query); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if fake.calls != 0 {
				t.Fatalf("invalid input reached the reader %d times", fake.calls)
			}
		})
	}
}

func TestTasksClassifiesStoreFailureAsUnavailable(t *testing.T) {
	fake := &fakeReader{err: errors.New("driver exploded")}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Tasks(context.Background(), "user-1", api.AdminTaskQuery{Status: "failed"})
	if err == nil {
		t.Fatal("expected a classified storage error")
	}
	if !errclass.Is(err, errclass.ClassUnavailable) {
		t.Fatalf("class = %s, want unavailable", errclass.ClassOf(err))
	}
	if errclass.Code(err) != "task.store" {
		t.Fatalf("code = %q, want task.store", errclass.Code(err))
	}
}

func TestTasksReturnsEmptyPageWithNonNilItems(t *testing.T) {
	fake := &fakeReader{page: api.TaskListPage{Items: nil, Total: 0}}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.Tasks(context.Background(), "user-1", api.AdminTaskQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("items = %#v, want non-nil empty slice", page.Items)
	}
	if page.Total != 0 || page.Page != 1 || page.PageSize != api.DefaultTaskPageSize {
		t.Fatalf("page = %+v", page)
	}
}

func TestCountsReturnsFakeCounts(t *testing.T) {
	want := api.AdminTaskCounts{Total: 3, Queued: 1, Running: 1, Succeeded: 1, Failed: 1, Canceled: 0}
	fake := &fakeReader{counts: want}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	counts, err := svc.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fake.countsCalls != 1 {
		t.Fatalf("counts reader calls = %d", fake.countsCalls)
	}
	if counts != want {
		t.Fatalf("counts = %+v, want %+v", counts, want)
	}
}

func TestCountsClassifiesStoreFailureAsUnavailable(t *testing.T) {
	fake := &fakeReader{err: errors.New("driver exploded")}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Counts(context.Background())
	if err == nil {
		t.Fatal("expected a classified storage error")
	}
	if !errclass.Is(err, errclass.ClassUnavailable) {
		t.Fatalf("class = %s, want unavailable", errclass.ClassOf(err))
	}
	if errclass.Code(err) != "task.store" {
		t.Fatalf("code = %q, want task.store", errclass.Code(err))
	}
}

func TestQueuedTasksNormalizesQueueQuery(t *testing.T) {
	cases := []struct {
		name  string
		query api.AdminQueueQuery
		want  api.AdminQueueQuery
	}{
		{"defaults", api.AdminQueueQuery{}, api.AdminQueueQuery{Page: 1, PageSize: api.DefaultTaskPageSize}},
		{"explicit", api.AdminQueueQuery{Page: 3, PageSize: 7}, api.AdminQueueQuery{Page: 3, PageSize: 7}},
		{"max_page_size", api.AdminQueueQuery{PageSize: api.MaxTaskPageSize}, api.AdminQueueQuery{Page: 1, PageSize: api.MaxTaskPageSize}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeReader{page: api.TaskListPage{Items: []api.TaskListItem{}, Total: 0}}
			svc, err := New(Deps{Reader: fake})
			if err != nil {
				t.Fatal(err)
			}
			page, err := svc.QueuedTasks(context.Background(), tc.query)
			if err != nil {
				t.Fatalf("QueuedTasks: %v", err)
			}
			if fake.queueCalls != 1 || fake.queueQuery != tc.want {
				t.Fatalf("queue query = %+v, want %+v", fake.queueQuery, tc.want)
			}
			if page.Page != tc.want.Page || page.PageSize != tc.want.PageSize {
				t.Fatalf("page = %+v, want paging %d/%d", page, tc.want.Page, tc.want.PageSize)
			}
		})
	}
}

func TestQueuedTasksRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name  string
		query api.AdminQueueQuery
	}{
		{"negative_page", api.AdminQueueQuery{Page: -1}},
		{"negative_page_size", api.AdminQueueQuery{PageSize: -1}},
		{"oversize_page_size", api.AdminQueueQuery{PageSize: api.MaxTaskPageSize + 1}},
		{"overflow_page", api.AdminQueueQuery{Page: int(^uint(0) >> 1), PageSize: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeReader{}
			svc, err := New(Deps{Reader: fake})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.QueuedTasks(context.Background(), tc.query); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if fake.queueCalls != 0 {
				t.Fatalf("invalid input reached the reader %d times", fake.queueCalls)
			}
		})
	}
}

func TestQueuedTasksReturnsEmptyPageWithNonNilItems(t *testing.T) {
	fake := &fakeReader{page: api.TaskListPage{Items: nil, Total: 0}}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.QueuedTasks(context.Background(), api.AdminQueueQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("items = %#v, want non-nil empty slice", page.Items)
	}
	if page.Total != 0 || page.Page != 1 || page.PageSize != api.DefaultTaskPageSize {
		t.Fatalf("page = %+v", page)
	}
}

func TestQueuedTasksClassifiesStoreFailureAsUnavailable(t *testing.T) {
	fake := &fakeReader{err: errors.New("driver exploded")}
	svc, err := New(Deps{Reader: fake})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.QueuedTasks(context.Background(), api.AdminQueueQuery{})
	if err == nil {
		t.Fatal("expected a classified storage error")
	}
	if !errclass.Is(err, errclass.ClassUnavailable) {
		t.Fatalf("class = %s, want unavailable", errclass.ClassOf(err))
	}
	if errclass.Code(err) != "task.store" {
		t.Fatalf("code = %q, want task.store", errclass.Code(err))
	}
}
