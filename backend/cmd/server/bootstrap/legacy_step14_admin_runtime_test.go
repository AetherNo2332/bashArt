package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"reflect"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/accounts"
	"yingce/backend/internal/channeladmin/auditview"
	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/systeminfo"
	taskmod "yingce/backend/internal/task"
)

func step14TestNilAdminRuntime(value any) bool {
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

type step14TestAdminAuditAdapter struct{ domain *channeladmin.Service }

func (a step14TestAdminAuditAdapter) AppendAdminAudit(actor *model.User, action, target, id, summary string, raw json.RawMessage) error {
	return a.domain.AppendAdminAudit(actor, action, target, id, summary, raw)
}

func (a step14TestAdminAuditAdapter) AdminUserDetail(actor *model.User, id string) (json.RawMessage, error) {
	return step14TestAdminJSON(a.domain.AdminUserDetail(actor, id))
}

func (a step14TestAdminAuditAdapter) AdminUserLedger(actor *model.User, id, kind string, page, limit int) (*channeladmin.WalletSummary, error) {
	return a.domain.AdminUserLedger(actor, id, kind, page, limit)
}

func (a step14TestAdminAuditAdapter) AdminUserTasks(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return step14TestAdminJSON(a.domain.AdminUserTasks(actor, id, page, limit))
}

func (a step14TestAdminAuditAdapter) AdminUserAuditEvents(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return step14TestAdminJSON(a.domain.AdminUserAuditEvents(actor, id, page, limit))
}

func step14TestAdminJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

type step14TestAdminLoginStore struct{ *repository.Repository }

func (a step14TestAdminLoginStore) LoginLogs(f loginadmin.Filter, limit, offset int) ([]model.LoginLog, int64, error) {
	return a.Repository.LoginLogs(repository.LoginLogFilter{Keyword: f.Keyword, Event: f.Event, Method: f.Method, Result: f.Result, IP: f.IP, From: f.From, To: f.To}, limit, offset)
}

func (a step14TestAdminLoginStore) LoginLog(id string) (*model.LoginLog, error) {
	v, e := a.Repository.LoginLog(id)
	return v, step14TestMapAdminNotFound(e, loginadmin.ErrNotFound)
}

type step14TestAdminSystemStore struct{ *repository.Repository }

func (a step14TestAdminSystemStore) DatabaseRuntimeStats(ctx context.Context) (systeminfo.DatabaseRuntimeStats, error) {

	v, e := a.Repository.DatabaseRuntimeStats(ctx)

	out := systeminfo.DatabaseRuntimeStats{Driver: v.Driver, Connected: v.Connected, LatencyMs: v.LatencyMs, DatabaseBytes: v.DatabaseBytes, Schema: systeminfo.SchemaStatus{Current: v.Schema.Current, Expected: v.Schema.Expected, Ready: v.Schema.Ready}, Pool: systeminfo.DatabasePoolStats(v.Pool)}

	if v.Postgres != nil {
		p := systeminfo.PostgresRuntimeStats(*v.Postgres)
		out.Postgres = &p
	}
	return out, e

}

type step14TestAdminCoordinatorSource interface {
	HasRedis() bool
	Redis() *redis.Client
	LocalRateCount() int
	ClearLocalRate() int
}

type step14TestAdminCoordinator struct {
	source step14TestAdminCoordinatorSource
}

func (a step14TestAdminCoordinator) Snapshot(ctx context.Context) systeminfo.SystemPerformanceRedis {

	result := systeminfo.SystemPerformanceRedis{Mode: "local", StatusMessage: "未配置 Redis，当前使用单实例本地协调", CacheGroups: make([]systeminfo.SystemPerformanceCacheGroup, 0, len(systeminfo.CacheDefinitions()))}

	if step14TestNilAdminRuntime(a.source) || !a.source.HasRedis() {
		var keys int64
		if !step14TestNilAdminRuntime(a.source) {
			keys = int64(a.source.LocalRateCount())
		}
		result.CacheGroups = append(result.CacheGroups, systeminfo.SystemPerformanceCacheGroup{ID: "rateLimits", Label: "本地请求频控", Keys: keys, Clearable: true})
		return result
	}

	result.Configured, result.Mode = true, "redis"
	started := time.Now()
	client := a.source.Redis()

	if client == nil || client.Ping(ctx).Err() != nil {
		result.StatusMessage = "Redis 暂时不可用"
		return result
	}

	result.Connected = true
	result.LatencyMs = max(1, time.Since(started).Milliseconds())
	result.StatusMessage = "Redis 连接正常"

	if size, e := client.DBSize(ctx).Result(); e == nil {
		result.Keys = size
	}

	if info, e := client.Info(ctx, "server", "clients", "memory", "stats").Result(); e == nil {
		legacyFixturePopulateAdminRedisInfo(&result, info)
	}

	p := client.PoolStats()
	result.Pool = systeminfo.SystemPerformanceRedisPool{Hits: p.Hits, Misses: p.Misses, Timeouts: p.Timeouts, TotalConnections: p.TotalConns, IdleConnections: p.IdleConns, StaleConnections: p.StaleConns, PendingRequests: p.PendingRequests}

	for _, d := range systeminfo.CacheDefinitions() {
		count, _ := legacyFixtureScanAdminRedis(ctx, client, d.Pattern, false)
		result.CacheGroups = append(result.CacheGroups, systeminfo.SystemPerformanceCacheGroup{ID: d.ID, Label: d.Label, Keys: count, Clearable: true})
	}
	return result

}

func legacyFixturePopulateAdminRedisInfo(r *systeminfo.SystemPerformanceRedis, info string) {

	v := observability.ParseRedisInfo(info)
	r.Version = v["redis_version"]
	r.UptimeSeconds = observability.RedisInfoInt(v, "uptime_in_seconds")
	r.UsedMemoryBytes = observability.RedisInfoInt(v, "used_memory")
	r.PeakMemoryBytes = observability.RedisInfoInt(v, "used_memory_peak")
	r.MaxMemoryBytes = observability.RedisInfoInt(v, "maxmemory")
	r.MaxMemoryPolicy = v["maxmemory_policy"]
	r.Clients = observability.RedisInfoInt(v, "connected_clients")
	r.BlockedClients = observability.RedisInfoInt(v, "blocked_clients")
	r.OpsPerSecond = observability.RedisInfoInt(v, "instantaneous_ops_per_sec")
	r.ExpiredKeys = observability.RedisInfoInt(v, "expired_keys")
	r.EvictedKeys = observability.RedisInfoInt(v, "evicted_keys")
	r.HitRate = observability.RedisCacheHitRate(observability.RedisInfoInt(v, "keyspace_hits"), observability.RedisInfoInt(v, "keyspace_misses"))

}

func (a step14TestAdminCoordinator) ClearRuntime(ctx context.Context) ([]systeminfo.AdminCacheClearGroupResult, error) {

	out := []systeminfo.AdminCacheClearGroupResult{}
	if step14TestNilAdminRuntime(a.source) {
		return out, nil
	}

	if !a.source.HasRedis() {
		return append(out, systeminfo.AdminCacheClearGroupResult{ID: "rateLimits", DeletedKeys: int64(a.source.ClearLocalRate())}), nil
	}

	if a.source.Redis() == nil {
		return nil, errors.New("清理 Redis 运行时缓存失败")
	}

	for _, d := range systeminfo.CacheDefinitions() {
		n, e := legacyFixtureScanAdminRedis(ctx, a.source.Redis(), d.Pattern, true)
		if e != nil {
			return nil, errors.New("清理 Redis 运行时缓存失败")
		}
		out = append(out, systeminfo.AdminCacheClearGroupResult{ID: d.ID, DeletedKeys: n})
	}
	return out, nil

}

func legacyFixtureScanAdminRedis(ctx context.Context, client *redis.Client, pattern string, remove bool) (int64, error) {

	var cursor uint64
	var count int64

	for {
		keys, next, e := client.Scan(ctx, cursor, pattern, 200).Result()
		if e != nil {
			return count, e
		}
		if remove && len(keys) > 0 {
			n, e := client.Unlink(ctx, keys...).Result()
			if e != nil {
				return count, e
			}
			count += n
		} else if !remove {
			count += int64(len(keys))
		}
		cursor = next
		if cursor == 0 {
			return count, nil
		}
	}

}

var _ auditview.ChannelAdminPort = step14TestAdminAuditAdapter{}

var _ systeminfo.CoordinatorPort = step14TestAdminCoordinator{}

var _ loginadmin.Store = step14TestAdminLoginStore{}

var _ loginadmin.RejectedLoginPort = (*auth.Service)(nil)

func step14TestMapAdminNotFound(err, domain error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step14TestBoundaryError{cause: err, target: domain}
	}
	return err
}

type step14TestAdminAccountStore struct{ *repository.Repository }

func (a step14TestAdminAccountStore) UserCreditTotals(ids []string) ([]accounts.CreditTotal, error) {
	v, e := a.Repository.UserCreditTotals(ids)
	if e != nil {
		return nil, e
	}
	out := make([]accounts.CreditTotal, 0, len(v))
	for id, t := range v {
		out = append(out, accounts.CreditTotal{UserID: id, RechargedMicrocredits: t.RechargedMicrocredits, ConsumedMicrocredits: t.ConsumedMicrocredits})
	}
	return out, nil
}

func (a step14TestAdminAccountStore) ChannelModelReferences(ids []string) ([]accounts.ChannelReference, error) {
	v, e := a.Repository.ChannelModelReferences(ids)
	if e != nil {
		return nil, e
	}
	out := make([]accounts.ChannelReference, 0, len(v))
	for _, t := range v {
		out = append(out, accounts.ChannelReference{ChannelID: t.ChannelID, ModelKey: t.ModelKey, DisplayName: t.DisplayName, Enabled: t.Enabled})
	}
	return out, nil
}

func (a step14TestAdminAccountStore) UserByUsername(id string) (*model.User, error) {
	v, e := a.Repository.UserByUsername(id)
	return v, step14TestMapAdminNotFound(e, accounts.ErrNotFound)
}

func (a step14TestAdminAccountStore) UserByEmail(id string) (*model.User, error) {
	v, e := a.Repository.UserByEmail(id)
	return v, step14TestMapAdminNotFound(e, accounts.ErrNotFound)
}

func (a step14TestAdminAccountStore) CreateUser(v *model.User) error { return a.Repository.Create(v) }

func (a step14TestAdminAccountStore) SaveUser(v *model.User) error { return a.Repository.Save(v) }

func (a step14TestAdminAccountStore) BulkDisableUsers(actor string, ids []string, events []model.AdminAuditEvent, now time.Time) ([]model.User, error) {
	v, e := a.Repository.BulkDisableUsers(actor, ids, events, now)
	for _, pair := range []struct{ source, target error }{{repository.ErrBulkUserNotFound, accounts.ErrBulkUserNotFound}, {repository.ErrBulkCurrentAdmin, accounts.ErrBulkCurrentAdmin}, {repository.ErrBulkLastActiveAdmin, accounts.ErrBulkLastActiveAdmin}} {
		if errors.Is(e, pair.source) {
			return v, step14TestBoundaryError{cause: e, target: pair.target}
		}
	}
	return v, e
}

type step14TestAdminDefaultsStore struct{ *repository.Repository }

func (a step14TestAdminDefaultsStore) Skill(id string) (*model.Skill, error) {
	v, e := a.Repository.Skill(id)
	return v, step14TestMapAdminNotFound(e, defaults.ErrNotFound)
}

func (a step14TestAdminDefaultsStore) SkillVersion(id string) (*model.SkillVersion, error) {
	v, e := a.Repository.SkillVersion(id)
	return v, step14TestMapAdminNotFound(e, defaults.ErrNotFound)
}

func (a step14TestAdminDefaultsStore) WithSeedTx(fn func(defaults.SeedTx) error) error {
	return a.Repository.Transaction(func(tx *repository.Repository) error {
		return fn(step14TestAdminDefaultsTx{step14TestAdminDefaultsStore{tx}})
	})
}

type step14TestAdminDefaultsTx struct{ step14TestAdminDefaultsStore }

type step14TestAdminRecordingStore struct{ *repository.Repository }

func (a step14TestAdminRecordingStore) AsyncMediaAPICallRoot(log model.ApiCallLog) (*model.ApiCallLog, error) {
	v, e := a.Repository.AsyncMediaAPICallRoot(log)
	return v, step14TestMapAdminNotFound(e, recording.ErrNotFound)
}

func (a step14TestAdminRecordingStore) SaveLog(v *model.ApiCallLog) error {
	return a.Repository.Save(v)
}

type step14TestAdminQuotaHost interface {
	ResourceStorageLocker() sync.Locker
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

func step14TestSaveAdminLogWithinQuota(repo *repository.Repository, host step14TestAdminQuotaHost, log model.ApiCallLog) error {

	policy, e := host.RuntimePolicy()
	if e != nil {
		return e
	}
	locker := host.ResourceStorageLocker()
	if step14TestNilAdminRuntime(locker) {
		return recording.ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	usage, e := repo.UserStorageUsage(log.UserID)
	if e != nil {
		return e
	}

	size := int64(len(log.Path) + len(log.Model) + len(log.ProviderRequestID) + len(log.ErrorCode) + len(log.Error) + len(log.UpstreamURL) + len(log.RequestContentType) + len(log.RequestBody) + len(log.ResponseBody))

	if e := taskmod.ValidateAPICallLogQuota(usage, size, policy.Resource); e != nil {
		return e
	}
	return repo.Create(&log)

}

type step14TestAdminStorageStore struct{ *repository.Repository }

func (a step14TestAdminStorageStore) AdminResources(f adminstorage.AdminResourceFilter) ([]model.Resource, int64, error) {
	return a.Repository.AdminResources(repository.AdminResourceFilter(f))
}

func (a step14TestAdminStorageStore) UsersByIDs(ids []string) ([]model.User, error) {
	v, e := a.Repository.UsersByIDs(ids)
	if e != nil {
		return nil, e
	}
	out := make([]model.User, 0, len(v))
	for _, u := range v {
		out = append(out, u)
	}
	return out, nil
}

func (a step14TestAdminStorageStore) Resource(id string) (*model.Resource, error) {
	v, e := a.Repository.Resource(id)
	return v, step14TestMapAdminNotFound(e, adminstorage.ErrNotFound)
}

func (a step14TestAdminStorageStore) ResourceStorageSummary() (adminstorage.ResourceStorageSummary, error) {
	v, e := a.Repository.ResourceStorageSummary()
	return adminstorage.ResourceStorageSummary(v), e
}

func (a step14TestAdminStorageStore) ResourceKindStats() ([]adminstorage.ResourceKindStat, error) {
	v, e := a.Repository.ResourceKindStats()
	if e != nil {
		return nil, e
	}
	out := make([]adminstorage.ResourceKindStat, len(v))
	for i, t := range v {
		out[i] = adminstorage.ResourceKindStat(t)
	}
	return out, nil
}

func (a step14TestAdminStorageStore) ResourceProviderStats() ([]adminstorage.ResourceProviderStat, error) {
	v, e := a.Repository.ResourceProviderStats()
	if e != nil {
		return nil, e
	}
	out := make([]adminstorage.ResourceProviderStat, len(v))
	for i, t := range v {
		out[i] = adminstorage.ResourceProviderStat(t)
	}
	return out, nil
}

func (a step14TestAdminStorageStore) ResourceOffloadSummary() (adminstorage.ResourceOffloadSummary, error) {
	v, e := a.Repository.ResourceOffloadSummary()
	return adminstorage.ResourceOffloadSummary(v), e
}

func (a step14TestAdminStorageStore) ResourceReferenceSnapshot(user, exclude string, ids []string) (adminstorage.ResourceReferenceSnapshot, error) {
	v, e := a.Repository.ResourceReferenceSnapshot(user, exclude, ids)
	if e != nil {
		return adminstorage.ResourceReferenceSnapshot{}, e
	}
	out := adminstorage.ResourceReferenceSnapshot{Documents: make([]adminstorage.ResourceReferenceDocument, len(v.Documents)), Direct: make([]adminstorage.ResourceDirectReference, len(v.Direct))}
	for i, t := range v.Documents {
		out.Documents[i] = adminstorage.ResourceReferenceDocument(t)
	}
	for i, t := range v.Direct {
		out.Direct[i] = adminstorage.ResourceDirectReference(t)
	}
	return out, nil
}

func (a step14TestAdminStorageStore) AnnouncementResourceReferences(ids []string) ([]adminstorage.ResourceDirectReference, error) {
	v, e := a.Repository.AnnouncementResourceReferences(ids)
	if e != nil {
		return nil, e
	}
	out := make([]adminstorage.ResourceDirectReference, len(v))
	for i, t := range v {
		out[i] = adminstorage.ResourceDirectReference(t)
	}
	return out, nil
}

func (a step14TestAdminStorageStore) DeleteAdminResources(rows []model.Resource, jobs []model.ResourceDeletionJob, events []model.AdminAuditEvent) error {
	e := a.Repository.DeleteAdminResources(rows, jobs, events)
	for _, pair := range []struct{ source, target error }{{repository.ErrAdminResourceDeleteChanged, adminstorage.ErrAdminResourceDeleteChanged}, {repository.ErrAdminResourceStillReferenced, adminstorage.ErrAdminResourceStillReferenced}, {repository.ErrCanvasHistoryResourceReferenced, adminstorage.ErrCanvasHistoryResourceReferenced}} {
		if errors.Is(e, pair.source) {
			return step14TestBoundaryError{cause: e, target: pair.target}
		}
	}
	return e
}

type step14TestAdminHealthStore struct{ *repository.Repository }

func (a step14TestAdminHealthStore) SystemChannels(include bool) ([]health.Channel, error) {
	v, e := a.Repository.SystemChannels(include)
	if e != nil {
		return nil, e
	}
	out := make([]health.Channel, len(v))
	for i, t := range v {
		out[i] = health.Channel{ID: t.ID, Name: t.Name, Enabled: t.Enabled}
	}
	return out, nil
}

func (a step14TestAdminHealthStore) AdminModelHealthLogs(from, to time.Time, ids []string, limit int) ([]model.ApiCallLog, error) {
	return a.Repository.AdminModelHealthLogs(repository.PublicModelAvailabilityFilter{From: from, To: to, ChannelIDs: ids}, limit)
}

func (a step14TestAdminHealthStore) ModelState(channel, id string) (health.ModelState, error) {
	if _, e := a.Repository.AdminSystemChannel(channel); e != nil {
		return health.ModelState{}, e
	}
	v, e := a.Repository.ChannelModelByID(channel, id)
	if e != nil {
		return health.ModelState{}, e
	}
	return health.ModelState{ID: v.ID, ModelKey: v.ModelKey, Enabled: v.Enabled, Protocol: string(v.Protocol), Capability: v.Capability}, nil
}

type step14TestAdminHealthChannels struct {
	repo       *repository.Repository
	domain     *channeladmin.Service
	syncNames  func(string) error
	invalidate func()
}

func (a step14TestAdminHealthChannels) AdminChannelModelsRaw(actor *model.User, id string) ([]json.RawMessage, error) {
	items, e := a.domain.AdminChannelModels(actor, id)
	if e != nil {
		return nil, e
	}
	out := make([]json.RawMessage, len(items))
	for i, item := range items {
		raw, e := step14TestAdminHealthModelJSON(item)
		if e != nil {
			return nil, e
		}
		out[i] = raw
	}
	return out, nil
}

func (a step14TestAdminHealthChannels) SyncChannelModelNames(id string) error { return a.syncNames(id) }

func (a step14TestAdminHealthChannels) InvalidateRouteCatalog() { a.invalidate() }

func (a step14TestAdminHealthChannels) ChannelModelRaw(channel, id string) (json.RawMessage, error) {
	item, err := a.repo.ChannelModelByID(channel, id)
	if err != nil {
		return nil, err
	}
	return step14TestAdminHealthModelJSON(*item)
}

type step14TestAdminHealthPriceTier struct {
	model.ChannelModelPriceTier
	CostPricing model.CreditCostPricing `json:"costPricing"`
}

func step14TestAdminHealthModelJSON(item model.ChannelModel) (json.RawMessage, error) {
	tiers := make([]step14TestAdminHealthPriceTier, 0, len(item.PriceTiers))
	for _, tier := range item.PriceTiers {
		tiers = append(tiers, step14TestAdminHealthPriceTier{ChannelModelPriceTier: tier, CostPricing: tier.CostPricing})
	}
	return json.Marshal(struct {
		model.ChannelModel
		PriceTiers []step14TestAdminHealthPriceTier `json:"priceTiers"`
	}{ChannelModel: item, PriceTiers: tiers})
}

type step14TestAdminQuotaAdapter struct {
	locker sync.Locker
	policy func() (platform.RuntimePolicySetting, error)
}

func (a step14TestAdminQuotaAdapter) ResourceStorageLocker() sync.Locker { return a.locker }

func (a step14TestAdminQuotaAdapter) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return a.policy()
}

var _ accounts.Store = step14TestAdminAccountStore{}

var _ defaults.Store = step14TestAdminDefaultsStore{}

var _ defaults.SeedTx = step14TestAdminDefaultsTx{}

var _ recording.Store = step14TestAdminRecordingStore{}

var _ adminstorage.Store = step14TestAdminStorageStore{}

var _ health.Store = step14TestAdminHealthStore{}

// These test adapters call real repositories and domain rules, never copies of admission policy.

func injectAdminAccountsTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()
	injectGroupTestRuntime(t, svc)
	if svc.BillingApplication == nil {
		injectFinanceTestRuntime(t, svc)
	}

	domain, err := accounts.New(accounts.Options{Store: step14TestAdminAccountStore{Repository: svc.repo}, Credits: svc.BillingApplication, Groups: svc, Audit: step14TestAdminAuditAdapter{domain: channeladmin.New(svc.repo, channeladmin.Deps{})}})
	if err != nil {
		t.Fatal(err)
	}
	svc.AdminAccounts = domain
	return svc

}

func injectAdminDefaultsTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("agent defaults fixture requires repository")
	}
	if svc.AgentSessionSkills == nil {
		runtime, err := newStep17SessionSkill(svc.repo, skills.New(svc.repo, svc.dataDir, nil))
		if err != nil {
			t.Fatal(err)
		}
		svc.AgentSessionSkills = runtime
	}
	store := step14TestAdminDefaultsStore{Repository: svc.repo}
	domain, err := defaults.New(defaults.Options{Store: store, Transactions: store, Locker: &sync.Mutex{}, IndexContextBytes: svc.AdminDefaultSkillIndexBytes, SelectedSkills: svc.AdminSelectedDefaultSkills})
	if err != nil {
		t.Fatal(err)
	}
	svc.AgentDefaultSkills = domain
	return svc

}

func injectAdminStorageTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()
	if svc.ResourceService == nil {
		injectResourceTestRuntime(t, svc)
	}

	if svc.APICallRecording == nil {
		injectAdminRecordingTestRuntime(t, svc)
	}

	domain, err := adminstorage.New(adminstorage.Options{Store: step14TestAdminStorageStore{Repository: svc.repo}, Locker: svc.ResourceStorageLocker(), Media: svc.ResourceService, AppearanceReferences: svc.AdminAppearanceResourceReferences, KickDeletionJobs: func(n int) { svc.Process.Worker().GoTask(func() { svc.ResourceService.DrainResourceDeletionJobs(n) }) }})
	if err != nil {
		t.Fatal(err)
	}
	svc.AdminResourceService = domain
	return svc

}

func injectAdminRecordingTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()
	if svc.AnalyticsApplication == nil {
		injectAdminAnalyticsTestRuntime(t, svc)
	}

	domain, err := recording.New(recording.Options{Store: step14TestAdminRecordingStore{Repository: svc.repo}, EstimateCallCost: svc.AnalyticsApplication.EstimateCallCost, SaveWithinQuota: func(log model.ApiCallLog) error {
		return step14TestSaveAdminLogWithinQuota(svc.repo, step14TestAdminQuotaAdapter{locker: svc.ResourceStorageLocker(), policy: svc.Platform().RuntimePolicy}, log)
	}, VideoPollInterval: polling.DefaultInterval})
	if err != nil {
		t.Fatal(err)
	}
	svc.APICallRecording = domain
	return svc

}

func injectAdminPerformanceTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()
	domain, err := systeminfo.NewAdminService(systeminfo.AdminOptions{
		Store:       step14TestAdminSystemStore{Repository: svc.repo},
		Coordinator: step14TestAdminCoordinator{source: svc.PlatformCoordinator()},
		Runtime:     systeminfo.RuntimePorts{Validate: svc.ValidateRuntime, ActiveTasks: svc.Process.ActiveTaskCount, ClearCaches: svc.ClearAdminMemoryCaches},
		Audit:       step14TestAdminAuditAdapter{domain: channeladmin.New(svc.repo, channeladmin.Deps{})},
		DataDir:     svc.dataDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.AdminPerformance = domain
	return svc

}

type step14TestBoundaryError struct{ cause, target error }

func (e step14TestBoundaryError) Error() string { return e.cause.Error() }

func (e step14TestBoundaryError) Unwrap() error { return e.cause }

func (e step14TestBoundaryError) Is(target error) bool { return target == e.target }
