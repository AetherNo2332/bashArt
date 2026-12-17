package views

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/modules/workbench/api"
)

type fakeStore struct {
	rows  []api.Submission
	total int
	err   error
}

func (s *fakeStore) ListSubmissions(context.Context, string, int, int) ([]api.Submission, int, error) {
	return s.rows, s.total, s.err
}

type fakeTasks struct {
	calls int
	view  api.TaskView
	err   error
}

func (t *fakeTasks) Snapshot(context.Context, api.Principal, string) (api.TaskView, error) {
	t.calls++
	return t.view, t.err
}

func viewsFixture() (*T, *fakeStore, *fakeTasks) {
	store := &fakeStore{rows: []api.Submission{{ID: "sub-1", UserID: "user-1", TaskID: "task-1"}}, total: 1}
	tasks := &fakeTasks{view: api.TaskView{TaskID: "task-1", Status: "queued", Snapshot: json.RawMessage(`{"id":"task-1"}`)}}
	svc, err := New(Deps{Store: store, Tasks: tasks})
	if err != nil {
		panic(err)
	}
	return svc, store, tasks
}

func TestList_JoinsEachTaskSnapshot(t *testing.T) {
	svc, _, tasks := viewsFixture()
	items, total, err := svc.List(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, 0, 0)
	if err != nil || total != 1 || len(items) != 1 || tasks.calls != 1 {
		t.Fatalf("items=%+v total=%d calls=%d err=%v", items, total, tasks.calls, err)
	}
	if string(items[0].Task) != `{"id":"task-1"}` {
		t.Fatalf("task snapshot = %s", items[0].Task)
	}
}

func TestList_RejectsBadPagingAndPropagatesSnapshotFailure(t *testing.T) {
	svc, store, tasks := viewsFixture()
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	if _, _, err := svc.List(context.Background(), principal, 101, 0); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("limit error = %v", err)
	}
	if _, _, err := svc.List(context.Background(), principal, 10, -1); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("offset error = %v", err)
	}
	store.err = errors.New("database down")
	if _, _, err := svc.List(context.Background(), principal, 10, 0); err == nil {
		t.Fatal("store failure was swallowed")
	}
	store.err = nil
	tasks.err = api.ErrUnavailable
	if _, _, err := svc.List(context.Background(), principal, 10, 0); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("snapshot failure = %v", err)
	}
	other := principal
	other.UserID = ""
	if _, _, err := svc.List(context.Background(), other, 10, 0); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty principal error = %v", err)
	}
}
