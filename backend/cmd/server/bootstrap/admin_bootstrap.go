package bootstrap

import (
	"errors"
	"reflect"
	"sync"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/accounts"
	"yingce/backend/internal/channeladmin/auditview"
	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/generation/polling"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/adminstore"
	"yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/systeminfo"
)

func nilAdminRuntime(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}

// adminOptions contains already-created authorities; no domain owns a second
// coordinator, lock or audit writer.
type adminOptions struct {
	DataDir                string
	ChannelAdmin           *channeladmin.Service
	Auth                   *auth.Service
	Analytics              *analytics.Application
	Credits                accounts.CreditPort
	Groups                 accounts.GroupPort
	StorageLocker          sync.Locker
	SkillDefaultsLocker    sync.Locker
	IndexContextBytes      func(string, string, string) int64
	SelectedSkills         func(string, string) ([]defaults.SelectedSkill, error)
	RuntimePolicy          func() (platform.RuntimePolicySetting, error)
	Media                  adminstorage.MediaPort
	AppearanceReferences   func([]string) []adminstorage.ResourceReferencesGroup
	KickDeletionJobs       func(int)
	PerformanceHost        systeminfo.RuntimeHost
	Coordinator            systeminfo.CoordinatorSource
	UpdateManager          updateadmin.UpdateManager
	SyncChannelModelNames  func(string) error
	InvalidateRouteCatalog func()
}

type adminRuntime struct {
	Users       *accounts.Service
	Skills      *defaults.Service
	Recording   *recording.Service
	Audit       *auditview.Service
	LoginLogs   *loginadmin.Service
	Storage     *adminstorage.Service
	Health      *health.Service
	Performance *systeminfo.AdminService
	Updates     *updateadmin.Service
	AuditWriter systeminfo.AuditPort
}

type adminGroups struct{ groups *modelaccess.GroupService }

func (g adminGroups) RequireExistingUserGroup(code string) (string, error) {
	if g.groups == nil {
		return "", modelaccess.ErrGroupsUnavailable
	}
	return g.groups.RequireExistingUserGroup(code)
}
func (g adminGroups) NormalizeUserGroupCode(code string) string {
	return modelaccess.NormalizeUserGroupCode(code)
}

func allTrue(values ...bool) bool {
	for _, value := range values {
		if !value {
			return false
		}
	}
	return true
}

func newAdminRuntime(repo *repository.Repository, o adminOptions) (*adminRuntime, error) {
	if repo == nil || !allTrue(o.ChannelAdmin != nil, o.Auth != nil, o.Analytics != nil,
		!nilAdminRuntime(o.StorageLocker), !nilAdminRuntime(o.SkillDefaultsLocker),
		!nilAdminRuntime(o.Coordinator), o.RuntimePolicy != nil,
		o.SyncChannelModelNames != nil, o.InvalidateRouteCatalog != nil) {
		return nil, errors.New("admin runtime: required authority missing")
	}
	store := adminstore.New(repo)
	audit, err := auditview.NewAuditAdapter(o.ChannelAdmin)
	if err != nil {
		return nil, err
	}
	users, err := accounts.New(accounts.Options{Store: store, Credits: o.Credits, Groups: o.Groups, Audit: audit})
	if err != nil {
		return nil, err
	}
	skills, err := defaults.New(defaults.Options{Store: store, Transactions: store, Locker: o.SkillDefaultsLocker, IndexContextBytes: o.IndexContextBytes, SelectedSkills: o.SelectedSkills})
	if err != nil {
		return nil, err
	}
	recordingService, err := recording.New(recording.Options{Store: store, EstimateCallCost: o.Analytics.EstimateCallCost, SaveWithinQuota: func(log model.ApiCallLog) error {
		return adminstore.SaveLogWithinQuota(repo, adminstore.QuotaAdapter{Locker: o.StorageLocker, Policy: o.RuntimePolicy}, log)
	}, VideoPollInterval: polling.DefaultInterval})
	if err != nil {
		return nil, err
	}
	auditView, err := auditview.New(audit)
	if err != nil {
		return nil, err
	}
	loginLogs, err := loginadmin.New(store, o.Auth)
	if err != nil {
		return nil, err
	}
	storageService, err := adminstorage.New(adminstorage.Options{Store: store, Locker: o.StorageLocker, Media: o.Media, AppearanceReferences: o.AppearanceReferences, KickDeletionJobs: o.KickDeletionJobs})
	if err != nil {
		return nil, err
	}
	channels, err := health.NewChannelAdminAdapter(health.ChannelAdminAdapterOptions{Domain: o.ChannelAdmin, Models: store, SyncChannelModelNames: o.SyncChannelModelNames, InvalidateRouteCatalog: o.InvalidateRouteCatalog})
	if err != nil {
		return nil, err
	}
	healthService, err := health.New(health.Options{Store: store, Channels: channels, Audit: audit})
	if err != nil {
		return nil, err
	}
	coordinator, err := systeminfo.NewCoordinatorAdapter(o.Coordinator)
	if err != nil {
		return nil, err
	}
	performance, err := systeminfo.NewAdminService(systeminfo.AdminOptions{Store: store, Coordinator: coordinator, Host: o.PerformanceHost, Audit: audit, DataDir: o.DataDir})
	if err != nil {
		return nil, err
	}
	return &adminRuntime{Users: users, Skills: skills, Recording: recordingService, Audit: auditView, LoginLogs: loginLogs, Storage: storageService, Health: healthService, Performance: performance, Updates: updateadmin.New(o.UpdateManager), AuditWriter: audit}, nil
}
