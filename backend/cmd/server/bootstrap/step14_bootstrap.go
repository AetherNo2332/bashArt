package bootstrap

import (
	"errors"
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
	"yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/systeminfo"
)

// Called after storage/resources and before builtin mutations or any worker.
func prepareStep14AdminDomains(repo *repository.Repository, svc *Host, dataDir string) error {
	if repo == nil || svc == nil || svc.ChannelRuntime == nil || svc.ChannelRuntime.Legacy == nil || svc.ModelRuntime == nil || svc.AnalyticsApplication == nil || svc.ResourceService == nil || svc.BillingApplication == nil {
		return errors.New("step14 admin bootstrap: authorities are not ready")
	}
	runtime, err := newStep14AdminRuntime(repo, step14AdminOptions{
		DataDir: dataDir, ChannelAdmin: svc.ChannelRuntime.Legacy, Auth: svc.Auth(), Analytics: svc.AnalyticsApplication,
		Credits: svc.BillingApplication, Groups: step14AdminGroups{svc.GroupService}, StorageLocker: svc.ResourceStorageLocker(), SkillDefaultsLocker: svc.AgentSkillDefaultsLocker(),
		IndexContextBytes: svc.AdminDefaultSkillIndexBytes, SelectedSkills: svc.AdminSelectedDefaultSkills,
		RuntimePolicy: svc.Platform().RuntimePolicy, Media: svc.ResourceService, AppearanceReferences: func(ids []string) []adminstorage.ResourceReferencesGroup {
			return step15AdminAppearanceReferences(svc.AppearanceRuntime, ids)
		},
		KickDeletionJobs: func(limit int) {
			svc.WorkerRuntime().GoTask(func() { svc.ResourceService.DrainResourceDeletionJobs(limit) })
		},
		PerformanceHost: step14PerformanceHost{validate: svc.ValidateRuntime, activeWorkers: svc.ActiveWorkerTasks, clearCaches: svc.ClearAdminMemoryCaches},
		Coordinator:     svc.PlatformCoordinator(), UpdateManager: svc.ConfiguredUpdateManager(),
		SyncChannelModelNames: func(id string) error {
			channel, err := repo.AdminSystemChannel(id)
			if err != nil {
				return err
			}
			return svc.ChannelRuntime.SyncChannelModelNames(channel.ID)
		}, InvalidateRouteCatalog: svc.ModelRuntime.InvalidateRouteCatalog,
	})
	if err != nil {
		return err
	}
	svc.AdminAccounts, svc.AgentDefaultSkills, svc.APICallRecording = runtime.Users, runtime.Skills, runtime.Recording
	svc.AdminAuditView, svc.AdminLoginLogService, svc.AdminResourceService = runtime.Audit, runtime.LoginLogs, runtime.Storage
	svc.AdminModelHealth, svc.AdminPerformance, svc.AdminUpdates = runtime.Health, runtime.Performance, runtime.Updates
	return nil
}

// step14AdminGroups scopes the account group checks to the existing group service;
// no second group store or Host aggregate is retained.
type step14AdminGroups struct{ groups *modelaccess.GroupService }

func (g step14AdminGroups) RequireExistingUserGroup(code string) (string, error) {
	if g.groups == nil {
		return "", modelaccess.ErrGroupsUnavailable
	}
	return g.groups.RequireExistingUserGroup(code)
}
func (g step14AdminGroups) NormalizeUserGroupCode(code string) string {
	return modelaccess.NormalizeUserGroupCode(code)
}

// step14PerformanceHost scopes systeminfo to the three runtime facts it needs;
// the admin runtime no longer receives the whole Host aggregate.
type step14PerformanceHost struct {
	validate      func() error
	activeWorkers func() int64
	clearCaches   func() int
}

func (h step14PerformanceHost) ValidateRuntime() error {
	if h.validate == nil {
		return errors.New("runtime validation unavailable")
	}
	return h.validate()
}
func (h step14PerformanceHost) ActiveWorkerTasks() int64 {
	if h.activeWorkers == nil {
		return 0
	}
	return h.activeWorkers()
}
func (h step14PerformanceHost) ClearAdminMemoryCaches() int {
	if h.clearCaches == nil {
		return 0
	}
	return h.clearCaches()
}

// step14AdminOptions contains already-created authorities; no domain owns a second coordinator/lock.
type step14AdminOptions struct {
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
	Coordinator            adminCoordinatorSource
	UpdateManager          updateadmin.UpdateManager
	SyncChannelModelNames  func(string) error
	InvalidateRouteCatalog func()
}
type step14AdminRuntime struct {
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

func newStep14AdminRuntime(repo *repository.Repository, o step14AdminOptions) (*step14AdminRuntime, error) {
	if repo == nil || o.ChannelAdmin == nil || o.Auth == nil || o.Analytics == nil || nilAdminRuntime(o.StorageLocker) || nilAdminRuntime(o.SkillDefaultsLocker) || nilAdminRuntime(o.Coordinator) || o.RuntimePolicy == nil || o.SyncChannelModelNames == nil || o.InvalidateRouteCatalog == nil {
		return nil, errors.New("admin runtime: required authority missing")
	}
	audit := adminAuditAdapter{domain: o.ChannelAdmin}
	users, e := accounts.New(accounts.Options{Store: adminAccountStore{repo}, Credits: o.Credits, Groups: o.Groups, Audit: audit})
	if e != nil {
		return nil, e
	}
	skills, e := defaults.New(defaults.Options{Store: adminDefaultsStore{repo}, Transactions: adminDefaultsStore{repo}, Locker: o.SkillDefaultsLocker, IndexContextBytes: o.IndexContextBytes, SelectedSkills: o.SelectedSkills})
	if e != nil {
		return nil, e
	}
	recordingService, e := recording.New(recording.Options{Store: adminRecordingStore{repo}, EstimateCallCost: o.Analytics.EstimateCallCost, SaveWithinQuota: func(log model.ApiCallLog) error {
		return saveAdminLogWithinQuota(repo, adminQuotaAdapter{locker: o.StorageLocker, policy: o.RuntimePolicy}, log)
	}, VideoPollInterval: polling.DefaultInterval})
	if e != nil {
		return nil, e
	}
	auditView, e := auditview.New(audit)
	if e != nil {
		return nil, e
	}
	loginLogs, e := loginadmin.New(adminLoginStore{repo}, o.Auth)
	if e != nil {
		return nil, e
	}
	storageService, e := adminstorage.New(adminstorage.Options{Store: adminStorageStore{repo}, Locker: o.StorageLocker, Media: o.Media, AppearanceReferences: o.AppearanceReferences, KickDeletionJobs: o.KickDeletionJobs})
	if e != nil {
		return nil, e
	}
	healthService, e := health.New(health.Options{Store: adminHealthStore{repo}, Channels: adminHealthChannels{repo: repo, domain: o.ChannelAdmin, syncNames: o.SyncChannelModelNames, invalidate: o.InvalidateRouteCatalog}, Audit: audit})
	if e != nil {
		return nil, e
	}
	performance, e := systeminfo.NewAdminService(systeminfo.AdminOptions{Store: adminSystemStore{repo}, Coordinator: adminCoordinator{source: o.Coordinator}, Host: o.PerformanceHost, Audit: audit, DataDir: o.DataDir})
	if e != nil {
		return nil, e
	}
	return &step14AdminRuntime{Users: users, Skills: skills, Recording: recordingService, Audit: auditView, LoginLogs: loginLogs, Storage: storageService, Health: healthService, Performance: performance, Updates: updateadmin.New(o.UpdateManager), AuditWriter: audit}, nil
}
