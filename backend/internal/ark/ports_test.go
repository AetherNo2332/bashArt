package ark

import (
	"context"
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// *repository.Repository 仍是当前组合根注入的实现；该断言保证 Store 端口
// 与 app 的既有接线保持结构兼容，端口漂移会在这里编译失败。
var _ Store = (*repository.Repository)(nil)

var errStoreDown = errors.New("store unavailable")

// stubStore 嵌入端口，测试只覆盖当前路径真正调用的方法；未覆盖的方法
// 若被调用会因 nil 接口 panic，从而暴露越界依赖。
type stubStore struct {
	Store
	systemSettingErr error
	adminGroupsErr   error
}

func (s stubStore) SystemSetting(string) (*model.SystemSetting, error) {
	if s.systemSettingErr != nil {
		return nil, s.systemSettingErr
	}
	return nil, nil
}

func (s stubStore) AdminArkPortraitGroups(AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error) {
	return nil, 0, s.adminGroupsErr
}

func TestLoadSettingFailsClosedWhenStoreFails(t *testing.T) {
	service := New(stubStore{systemSettingErr: errStoreDown}, &Host{})
	if _, _, err := service.LoadSetting(); !errors.Is(err, errStoreDown) {
		t.Fatalf("LoadSetting() error = %v, want %v", err, errStoreDown)
	}
}

func TestCreateArkVirtualGroupFailsClosedWhenStoreFails(t *testing.T) {
	service := New(stubStore{systemSettingErr: errStoreDown}, &Host{})
	_, err := service.CreateArkVirtualGroup(context.Background(), &model.User{ID: "user"}, ArkGroupInput{Name: "素材组"})
	if !errors.Is(err, errStoreDown) {
		t.Fatalf("CreateArkVirtualGroup() error = %v, want %v", err, errStoreDown)
	}
}

func TestCreateArkPortraitSessionFailsClosedWhenStoreFails(t *testing.T) {
	service := New(stubStore{systemSettingErr: errStoreDown}, &Host{})
	_, err := service.CreateArkPortraitSession(context.Background(), &model.User{ID: "user"}, "真人", "zh")
	if !errors.Is(err, errStoreDown) {
		t.Fatalf("CreateArkPortraitSession() error = %v, want %v", err, errStoreDown)
	}
}

func TestAdminArkGroupsFailsClosedWhenStoreFails(t *testing.T) {
	service := New(stubStore{adminGroupsErr: errStoreDown}, &Host{
		RequireAdmin:  func(*model.User) error { return nil },
		NormalizePage: func(page, limit int) (int, int) { return 1, 20 },
	})
	_, err := service.AdminArkGroups(&model.User{ID: "admin"}, AdminArkGroupQuery{})
	if !errors.Is(err, errStoreDown) {
		t.Fatalf("AdminArkGroups() error = %v, want %v", err, errStoreDown)
	}
}

func TestArkPortraitOverviewFailsClosedWhenStoreFails(t *testing.T) {
	service := New(stubStore{systemSettingErr: errStoreDown}, &Host{})
	_, err := service.ArkPortraitOverview(context.Background(), &model.User{ID: "user"})
	if !errors.Is(err, errStoreDown) {
		t.Fatalf("ArkPortraitOverview() error = %v, want %v", err, errStoreDown)
	}
}
