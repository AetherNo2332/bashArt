package logs

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	snapshot   api.TaskSnapshot
	readErr    error
	readCalls  int
	page       api.TaskLogPage
	listErr    error
	listCalls  int
	lastTaskID string
	lastQuery  api.TaskLogQuery
}

func (s *fakeStore) ReadTask(context.Context, string) (api.TaskSnapshot, error) {
	s.readCalls++
	if s.readErr != nil {
		return api.TaskSnapshot{}, s.readErr
	}
	return s.snapshot, nil
}

func (s *fakeStore) ListTaskLogs(_ context.Context, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	s.listCalls++
	s.lastTaskID = taskID
	s.lastQuery = query
	if s.listErr != nil {
		return api.TaskLogPage{}, s.listErr
	}
	return s.page, nil
}

func fixture() (*T, *fakeStore) {
	store := &fakeStore{snapshot: api.TaskSnapshot{ID: "task-1", UserID: "user-1"}}
	svc, err := New(Deps{Store: store})
	if err != nil {
		panic(err)
	}
	return svc, store
}

func owner() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user"}
}

func TestTaskLogs_OwnerScopedAndPaged(t *testing.T) {
	svc, store := fixture()
	store.page = api.TaskLogPage{Items: nil, Total: 3, Page: 99, PageSize: 99}
	page, err := svc.TaskLogs(context.Background(), owner(), "task-1", api.TaskLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if store.readCalls != 1 || store.listCalls != 1 || store.lastTaskID != "task-1" {
		t.Fatalf("store calls read=%d list=%d task=%q", store.readCalls, store.listCalls, store.lastTaskID)
	}
	if store.lastQuery != (api.TaskLogQuery{Page: 1, PageSize: api.DefaultTaskLogPageSize}) {
		t.Fatalf("normalized query = %+v", store.lastQuery)
	}
	if page.Items == nil || page.Total != 3 || page.Page != 1 || page.PageSize != api.DefaultTaskLogPageSize {
		t.Fatalf("page = %+v", page)
	}

	store.page = api.TaskLogPage{Items: []api.TaskLogEntry{{ID: "log-1"}}, Total: 1}
	page, err = svc.TaskLogs(context.Background(), owner(), "task-1", api.TaskLogQuery{Page: 2, PageSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	if store.lastQuery != (api.TaskLogQuery{Page: 2, PageSize: 5}) || page.Page != 2 || page.PageSize != 5 || len(page.Items) != 1 {
		t.Fatalf("explicit paging query=%+v page=%+v", store.lastQuery, page)
	}
}

func TestTaskLogs_ForeignMissingAndReadErrors(t *testing.T) {
	svc, store := fixture()
	if _, err := svc.TaskLogs(context.Background(), api.Principal{UserID: "user-2", OwnerKind: "user"}, "task-1", api.TaskLogQuery{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign task err = %v, want ErrNotFound", err)
	}
	if store.listCalls != 0 {
		t.Fatal("foreign task reached the log store")
	}

	store.readErr = api.ErrNotFound
	if _, err := svc.TaskLogs(context.Background(), owner(), "missing", api.TaskLogQuery{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing task err = %v, want ErrNotFound", err)
	}
	if store.listCalls != 0 {
		t.Fatal("missing task reached the log store")
	}

	store.readErr = nil
	boom := errors.New("log store down")
	store.listErr = boom
	if _, err := svc.TaskLogs(context.Background(), owner(), "task-1", api.TaskLogQuery{}); !errors.Is(err, boom) {
		t.Fatalf("store error = %v, want wrapped boom", err)
	}
}

func TestTaskLogs_InvalidInputFailsClosedBeforeStore(t *testing.T) {
	svc, store := fixture()
	cases := []struct {
		name      string
		principal api.Principal
		taskID    string
		query     api.TaskLogQuery
	}{
		{"blank_principal", api.Principal{}, "task-1", api.TaskLogQuery{}},
		{"non_user_principal", api.Principal{UserID: "user-1", OwnerKind: "org"}, "task-1", api.TaskLogQuery{}},
		{"blank_task", owner(), "  ", api.TaskLogQuery{}},
		{"negative_page", owner(), "task-1", api.TaskLogQuery{Page: -1}},
		{"negative_page_size", owner(), "task-1", api.TaskLogQuery{PageSize: -1}},
		{"page_size_above_max", owner(), "task-1", api.TaskLogQuery{PageSize: api.MaxTaskLogPageSize + 1}},
		{"page_overflow", owner(), "task-1", api.TaskLogQuery{Page: int(1) << 62, PageSize: 100}},
	}
	for _, tc := range cases {
		if _, err := svc.TaskLogs(context.Background(), tc.principal, tc.taskID, tc.query); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s err = %v, want ErrInvalid", tc.name, err)
		}
	}
	if store.readCalls != 0 || store.listCalls != 0 {
		t.Fatalf("invalid input reached store read=%d list=%d", store.readCalls, store.listCalls)
	}
}

func TestNew_RequiresStore(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("New without store err = %v, want ErrInvalid", err)
	}
}
