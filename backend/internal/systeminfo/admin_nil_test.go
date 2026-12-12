package systeminfo

import (
	"context"
	"errors"
	"testing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type nilStore struct{}

func (*nilStore) DatabaseRuntimeStats(context.Context) (DatabaseRuntimeStats, error) {
	panic("typed nil called")
}
func TestAdminRejectsTypedNilStore(t *testing.T) {
	var store *nilStore
	if _, e := NewAdminService(AdminOptions{Store: store}); e == nil {
		t.Fatal("typed nil accepted")
	}
}
func TestAdminAuthorizationPrecedesMissingDependencies(t *testing.T) {
	var s *AdminService
	_, e := s.AdminSystemPerformance(context.Background(), nil)
	var appErr *kernel.AppError
	if !errors.As(e, &appErr) || appErr.Status != 401 {
		t.Fatal("missing auth error")
	}
	if _, e = s.AdminSystemPerformance(context.Background(), &model.User{Role: model.UserRoleAdmin}); e == nil {
		t.Fatal("missing domain accepted")
	}
}
