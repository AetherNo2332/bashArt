package adapters

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

type fakeTaskLogStore struct {
	task      *model.Task
	taskErr   error
	appendErr error

	lookups  []string
	appended []*model.TaskLog
}

func (s *fakeTaskLogStore) ports() taskapp.ProjectLogPorts {
	return taskapp.ProjectLogPorts{
		Task: func(id string) (*model.Task, error) {
			s.lookups = append(s.lookups, id)
			return s.task, s.taskErr
		},
		Append: func(row *model.TaskLog) error {
			s.appended = append(s.appended, row)
			return s.appendErr
		},
	}
}

func TestProjectHostLogFailsClosedWithoutPorts(t *testing.T) {
	if err := New(Options{}).Log("user", "task", "info", "message", "detail"); !errors.Is(err, taskapp.ErrUnavailable) {
		t.Fatalf("nil ports = %v, want ErrUnavailable", err)
	}
}

func TestProjectHostLogForwardsTaskAndOwnerFields(t *testing.T) {
	store := &fakeTaskLogStore{task: &model.Task{TraceID: "trace-1", RequestID: "request-1"}}
	if err := New(Options{LogPorts: store.ports()}).Log("user-1", "task-1", "warn", "message", "detail"); err != nil {
		t.Fatalf("log: %v", err)
	}
	if len(store.lookups) != 1 || store.lookups[0] != "task-1" {
		t.Fatalf("task lookups = %v, want [task-1]", store.lookups)
	}
	if len(store.appended) != 1 {
		t.Fatalf("append calls = %d, want 1", len(store.appended))
	}
	row := store.appended[0]
	if row.ID == "" || row.UserID != "user-1" || row.TaskID != "task-1" ||
		row.TraceID != "trace-1" || row.RequestID != "request-1" ||
		row.Level != "warn" || row.Message != "message" || row.Payload != "detail" {
		t.Fatalf("appended row = %+v", row)
	}
}

func TestProjectHostLogKeepsAppendingWhenMetadataReadFails(t *testing.T) {
	store := &fakeTaskLogStore{taskErr: errors.New("task read failed")}
	if err := New(Options{LogPorts: store.ports()}).Log("user-1", "task-1", "info", "message", "detail"); err != nil {
		t.Fatalf("log = %v, want best-effort append", err)
	}
	if len(store.appended) != 1 {
		t.Fatalf("append calls = %d, want 1", len(store.appended))
	}
	row := store.appended[0]
	if row.TraceID != "" || row.RequestID != "" || row.TaskID != "task-1" || row.Payload != "detail" {
		t.Fatalf("best-effort row = %+v", row)
	}
}

func TestProjectHostLogTruncatesLongDetail(t *testing.T) {
	detail := strings.Repeat("a", 4200)
	store := &fakeTaskLogStore{task: &model.Task{}}
	if err := New(Options{LogPorts: store.ports()}).Log("user", "task", "info", "message", detail); err != nil {
		t.Fatalf("log: %v", err)
	}
	if len(store.appended) != 1 {
		t.Fatalf("append calls = %d, want 1", len(store.appended))
	}
	payload := store.appended[0].Payload
	if !strings.HasPrefix(payload, detail[:4000]) || !strings.Contains(payload, "已截断") {
		t.Fatalf("payload not truncated at 4000 bytes: %q", payload)
	}
}

func TestProjectHostLogReturnsPersistenceError(t *testing.T) {
	cause := errors.New("append failed")
	store := &fakeTaskLogStore{task: &model.Task{}, appendErr: cause}
	err := New(Options{LogPorts: store.ports()}).Log("user", "task", "info", "message", "detail")
	if !errors.Is(err, cause) {
		t.Fatalf("log = %v, want cause passthrough", err)
	}
}
