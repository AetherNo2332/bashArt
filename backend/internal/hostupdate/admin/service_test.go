package admin

import (
	"context"
	"errors"
	"testing"
	"yingce/backend/internal/hostupdate"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type nilManagerPort struct{}

func (*nilManagerPort) Status(context.Context) (hostupdate.Status, error) {
	panic("nil manager called")
}
func (*nilManagerPort) Check(context.Context) (hostupdate.Status, error) { panic("nil manager called") }
func (*nilManagerPort) Start(context.Context, string) (hostupdate.Status, error) {
	panic("nil manager called")
}
func (*nilManagerPort) Rollback(context.Context, string) (hostupdate.Status, error) {
	panic("nil manager called")
}
func TestTypedNilManagerRetainsStatusFallbackAndWriteFailure(t *testing.T) {
	var p *nilManagerPort
	s := New(p)
	actor := &model.User{Role: model.UserRoleAdmin}
	status, e := s.AdminUpdateStatus(context.Background(), actor)
	if e != nil || status.Supported || status.Operation.Phase != hostupdate.PhaseIdle {
		t.Fatalf("status=%+v error=%v", status, e)
	}
	_, e = s.AdminStartUpdate(context.Background(), actor, "v1")
	var ae *kernel.AppError
	if !errors.As(e, &ae) || ae.Status != 503 {
		t.Fatalf("error=%v", e)
	}
}
