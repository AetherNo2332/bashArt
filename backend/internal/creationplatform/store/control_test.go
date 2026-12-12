package store

import (
	"context"
	"errors"
	"testing"

	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type controlStub struct {
	cancelUser, cancelTask   string
	retryUser, retryTask     string
	recoverUser, recoverTask string
	woke                     bool
}

func (s *controlStub) CancelTask(_ context.Context, user, id string) (*model.Task, error) {
	s.cancelUser, s.cancelTask = user, id
	return nil, kernel.BadAuthRequest("cancel rejected")
}
func (s *controlStub) RetryTask(user, id string) (*model.Task, error) {
	s.retryUser, s.retryTask = user, id
	return nil, nil
}
func (s *controlStub) RecoverTaskMedia(user, id string) (*model.Task, error) {
	s.recoverUser, s.recoverTask = user, id
	return nil, nil
}
func (s *controlStub) WakeTaskDispatcher() { s.woke = true }

func TestControlDelegatesAndMapsActionErrors(t *testing.T) {
	stub := &controlStub{}
	control, err := NewControl(stub)
	if err != nil {
		t.Fatal(err)
	}
	err = control.Cancel(context.Background(), "user", "task")
	if value, ok := cpapp.AsError(err); !ok || value.Code != cpapp.CodeActionNotAllowed {
		t.Fatalf("cancel rejection not mapped: %v", err)
	}
	if stub.cancelUser != "user" || stub.cancelTask != "task" {
		t.Fatalf("cancel not delegated: %+v", stub)
	}
	if err := control.Retry(context.Background(), "user", "task"); err != nil {
		t.Fatal(err)
	}
	if err := control.RecoverMedia(context.Background(), "user", "task"); err != nil {
		t.Fatal(err)
	}
	control.WakeDispatcher()
	if !stub.woke || stub.retryUser != "user" || stub.recoverTask != "task" {
		t.Fatalf("actions not delegated: %+v", stub)
	}
	if _, err := NewControl(nil); !errors.Is(err, cpapp.ErrApplicationUnavailable) {
		t.Fatalf("nil actions accepted: %v", err)
	}
}
