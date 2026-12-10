package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/redis/go-redis/v9"

	"gorm.io/gorm"
	"reflect"
	"sync"
	"time"
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/accounts"
	"yingce/backend/internal/channeladmin/auditview"
	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/systeminfo"
	taskmod "yingce/backend/internal/task"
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

type adminAuditAdapter struct{ domain *channeladmin.Service }

func (a adminAuditAdapter) AppendAdminAudit(actor *model.User, action, target, id, summary string, raw json.RawMessage) error {
	return a.domain.AppendAdminAudit(actor, action, target, id, summary, raw)
}
func (a adminAuditAdapter) AdminUserDetail(actor *model.User, id string) (json.RawMessage, error) {
	return adminJSON(a.domain.AdminUserDetail(actor, id))
}
func (a adminAuditAdapter) AdminUserLedger(actor *model.User, id, kind string, page, limit int) (*channeladmin.WalletSummary, error) {
	return a.domain.AdminUserLedger(actor, id, kind, page, limit)
}
func (a adminAuditAdapter) AdminUserTasks(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return adminJSON(a.domain.AdminUserTasks(actor, id, page, limit))
}
func (a adminAuditAdapter) AdminUserAuditEvents(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return adminJSON(a.domain.AdminUserAuditEvents(actor, id, page, limit))
}
func adminJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

type adminLoginStore struct{ *repository.Repository }

func (a adminLoginStore) LoginLogs(f loginadmin.Filter, limit, offset int) ([]model.LoginLog, int64, error) {
	return a.Repository.LoginLogs(repository.LoginLogFilter{Keyword: f.Keyword, Event: f.Event, Method: f.Method, Result: f.Result, IP: f.IP, From: f.From, To: f.To}, limit, offset)
}
func (a adminLoginStore) LoginLog(id string) (*model.LoginLog, error) {
	v, e := a.Repository.LoginLog(id)
	return v, mapAdminNotFound(e, loginadmin.ErrNotFound)
}

type adminSystemStore struct{ *repository.Repository }

func (a adminSystemStore) DatabaseRuntimeStats(ctx context.Context) (systeminfo.DatabaseRuntimeStats, error) {
	v, e := a.Repository.DatabaseRuntimeStats(ctx)
	return projectAdminDatabaseStats(v), e
}

// Projection preserves partial failure facts and leaves absent Postgres data nil.
func projectAdminDatabaseStats(v repository.DatabaseRuntimeStats) systeminfo.DatabaseRuntimeStats {
	out := systeminfo.DatabaseRuntimeStats{
		Driver: v.Driver, Connected: v.Connected, LatencyMs: v.LatencyMs, DatabaseBytes: v.DatabaseBytes,
		Schema: systeminfo.SchemaStatus{Current: v.Schema.Current, Expected: v.Schema.Expected, Ready: v.Schema.Ready},
		Pool:   systeminfo.DatabasePoolStats(v.Pool),
	}
	if v.Postgres != nil {
		p := systeminfo.PostgresRuntimeStats(*v.Postgres)
		out.Postgres = &p
	}
	return out
}

type adminCoordinatorSource interface {
	HasRedis() bool
	Redis() *redis.Client
	LocalRateCount() int
	ClearLocalRate() int
}
type adminCoordinator struct{ source adminCoordinatorSource }

func (a adminCoordinator) Snapshot(ctx context.Context) systeminfo.SystemPerformanceRedis {
	result := systeminfo.SystemPerformanceRedis{Mode: "local", StatusMessage: "未配置 Redis，当前使用单实例本地协调", CacheGroups: make([]systeminfo.SystemPerformanceCacheGroup, 0, len(systeminfo.CacheDefinitions()))}
	if nilAdminRuntime(a.source) || !a.source.HasRedis() {
		var keys int64
		if !nilAdminRuntime(a.source) {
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
		populateAdminRedisInfo(&result, info)
	}
	p := client.PoolStats()
	result.Pool = systeminfo.SystemPerformanceRedisPool{Hits: p.Hits, Misses: p.Misses, Timeouts: p.Timeouts, TotalConnections: p.TotalConns, IdleConnections: p.IdleConns, StaleConnections: p.StaleConns, PendingRequests: p.PendingRequests}
	for _, d := range systeminfo.CacheDefinitions() {
		count, _ := scanAdminRedis(ctx, client, d.Pattern, false)
		result.CacheGroups = append(result.CacheGroups, systeminfo.SystemPerformanceCacheGroup{ID: d.ID, Label: d.Label, Keys: count, Clearable: true})
	}
	return result
}
func populateAdminRedisInfo(r *systeminfo.SystemPerformanceRedis, info string) {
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
func (a adminCoordinator) ClearRuntime(ctx context.Context) ([]systeminfo.AdminCacheClearGroupResult, error) {
	out := []systeminfo.AdminCacheClearGroupResult{}
	if nilAdminRuntime(a.source) {
		return out, nil
	}
	if !a.source.HasRedis() {
		return append(out, systeminfo.AdminCacheClearGroupResult{ID: "rateLimits", DeletedKeys: int64(a.source.ClearLocalRate())}), nil
	}
	if a.source.Redis() == nil {
		return nil, errors.New("清理 Redis 运行时缓存失败")
	}
	for _, d := range systeminfo.CacheDefinitions() {
		n, e := scanAdminRedis(ctx, a.source.Redis(), d.Pattern, true)
		if e != nil {
			return nil, errors.New("清理 Redis 运行时缓存失败")
		}
		out = append(out, systeminfo.AdminCacheClearGroupResult{ID: d.ID, DeletedKeys: n})
	}
	return out, nil
}
func scanAdminRedis(ctx context.Context, client *redis.Client, pattern string, remove bool) (int64, error) {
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

// Constructors for all admin domains are assembled below; caller publishes only after success.
var _ auditview.ChannelAdminPort = adminAuditAdapter{}
var _ systeminfo.CoordinatorPort = adminCoordinator{}
var _ loginadmin.Store = adminLoginStore{}
var _ loginadmin.RejectedLoginPort = (*auth.Service)(nil)

func mapAdminNotFound(err, domain error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return adminBoundaryError{cause: err, target: domain}
	}
	return err
}

type adminAccountStore struct{ *repository.Repository }

func (a adminAccountStore) UserCreditTotals(ids []string) ([]accounts.CreditTotal, error) {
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

func (a adminAccountStore) ChannelModelReferences(ids []string) ([]accounts.ChannelReference, error) {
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

func (a adminAccountStore) UserByUsername(id string) (*model.User, error) {
	v, e := a.Repository.UserByUsername(id)
	return v, mapAdminNotFound(e, accounts.ErrNotFound)
}
func (a adminAccountStore) UserByEmail(id string) (*model.User, error) {
	v, e := a.Repository.UserByEmail(id)
	return v, mapAdminNotFound(e, accounts.ErrNotFound)
}
func (a adminAccountStore) CreateUser(v *model.User) error { return a.Repository.Create(v) }
func (a adminAccountStore) SaveUser(v *model.User) error   { return a.Repository.Save(v) }

func (a adminAccountStore) BulkDisableUsers(actor string, ids []string, events []model.AdminAuditEvent, now time.Time) ([]model.User, error) {
	v, e := a.Repository.BulkDisableUsers(actor, ids, events, now)
	for _, pair := range []struct{ source, target error }{{repository.ErrBulkUserNotFound, accounts.ErrBulkUserNotFound}, {repository.ErrBulkCurrentAdmin, accounts.ErrBulkCurrentAdmin}, {repository.ErrBulkLastActiveAdmin, accounts.ErrBulkLastActiveAdmin}} {
		if errors.Is(e, pair.source) {
			return v, adminBoundaryError{cause: e, target: pair.target}
		}
	}
	return v, e
}

type adminDefaultsStore struct{ *repository.Repository }

func (a adminDefaultsStore) Skill(id string) (*model.Skill, error) {
	v, e := a.Repository.Skill(id)
	return v, mapAdminNotFound(e, defaults.ErrNotFound)
}
func (a adminDefaultsStore) SkillVersion(id string) (*model.SkillVersion, error) {
	v, e := a.Repository.SkillVersion(id)
	return v, mapAdminNotFound(e, defaults.ErrNotFound)
}

func (a adminDefaultsStore) WithSeedTx(fn func(defaults.SeedTx) error) error {
	return a.Repository.Transaction(func(tx *repository.Repository) error { return fn(adminDefaultsTx{adminDefaultsStore{tx}}) })
}

type adminDefaultsTx struct{ adminDefaultsStore }

type adminRecordingStore struct{ *repository.Repository }

func (a adminRecordingStore) AsyncMediaAPICallRoot(log model.ApiCallLog) (*model.ApiCallLog, error) {
	v, e := a.Repository.AsyncMediaAPICallRoot(log)
	return v, mapAdminNotFound(e, recording.ErrNotFound)
}
func (a adminRecordingStore) SaveLog(v *model.ApiCallLog) error { return a.Repository.Save(v) }

type adminQuotaHost interface {
	ResourceStorageLocker() sync.Locker
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

func saveAdminLogWithinQuota(repo *repository.Repository, host adminQuotaHost, log model.ApiCallLog) error {
	policy, e := host.RuntimePolicy()
	if e != nil {
		return e
	}
	locker := host.ResourceStorageLocker()
	if nilAdminRuntime(locker) {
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

type adminStorageStore struct{ *repository.Repository }

func (a adminStorageStore) AdminResources(f adminstorage.AdminResourceFilter) ([]model.Resource, int64, error) {
	return a.Repository.AdminResources(repository.AdminResourceFilter(f))
}
func (a adminStorageStore) UsersByIDs(ids []string) ([]model.User, error) {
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
func (a adminStorageStore) Resource(id string) (*model.Resource, error) {
	v, e := a.Repository.Resource(id)
	return v, mapAdminNotFound(e, adminstorage.ErrNotFound)
}
func (a adminStorageStore) ResourceStorageSummary() (adminstorage.ResourceStorageSummary, error) {
	v, e := a.Repository.ResourceStorageSummary()
	return adminstorage.ResourceStorageSummary(v), e
}
func (a adminStorageStore) ResourceKindStats() ([]adminstorage.ResourceKindStat, error) {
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
func (a adminStorageStore) ResourceProviderStats() ([]adminstorage.ResourceProviderStat, error) {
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
func (a adminStorageStore) ResourceOffloadSummary() (adminstorage.ResourceOffloadSummary, error) {
	v, e := a.Repository.ResourceOffloadSummary()
	return adminstorage.ResourceOffloadSummary(v), e
}

func (a adminStorageStore) ResourceReferenceSnapshot(user, exclude string, ids []string) (adminstorage.ResourceReferenceSnapshot, error) {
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
func (a adminStorageStore) AnnouncementResourceReferences(ids []string) ([]adminstorage.ResourceDirectReference, error) {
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

func (a adminStorageStore) DeleteAdminResources(rows []model.Resource, jobs []model.ResourceDeletionJob, events []model.AdminAuditEvent) error {
	e := a.Repository.DeleteAdminResources(rows, jobs, events)
	for _, pair := range []struct{ source, target error }{{repository.ErrAdminResourceDeleteChanged, adminstorage.ErrAdminResourceDeleteChanged}, {repository.ErrAdminResourceStillReferenced, adminstorage.ErrAdminResourceStillReferenced}, {repository.ErrCanvasHistoryResourceReferenced, adminstorage.ErrCanvasHistoryResourceReferenced}} {
		if errors.Is(e, pair.source) {
			return adminBoundaryError{cause: e, target: pair.target}
		}
	}
	return e
}

type adminHealthStore struct{ *repository.Repository }

func (a adminHealthStore) SystemChannels(include bool) ([]health.Channel, error) {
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
func (a adminHealthStore) AdminModelHealthLogs(from, to time.Time, ids []string, limit int) ([]model.ApiCallLog, error) {
	return a.Repository.AdminModelHealthLogs(repository.PublicModelAvailabilityFilter{From: from, To: to, ChannelIDs: ids}, limit)
}
func (a adminHealthStore) ModelState(channel, id string) (health.ModelState, error) {
	if _, e := a.Repository.AdminSystemChannel(channel); e != nil {
		return health.ModelState{}, e
	}
	v, e := a.Repository.ChannelModelByID(channel, id)
	if e != nil {
		return health.ModelState{}, e
	}
	return health.ModelState{ID: v.ID, ModelKey: v.ModelKey, Enabled: v.Enabled, Protocol: string(v.Protocol), Capability: v.Capability}, nil
}

type adminHealthChannels struct {
	repo       *repository.Repository
	domain     *channeladmin.Service
	syncNames  func(string) error
	invalidate func()
}

func (a adminHealthChannels) AdminChannelModelsRaw(actor *model.User, id string) ([]json.RawMessage, error) {
	items, e := a.domain.AdminChannelModels(actor, id)
	if e != nil {
		return nil, e
	}
	out := make([]json.RawMessage, len(items))
	for i, item := range items {
		raw, e := adminHealthModelJSON(item)
		if e != nil {
			return nil, e
		}
		out[i] = raw
	}
	return out, nil
}
func (a adminHealthChannels) SyncChannelModelNames(id string) error { return a.syncNames(id) }
func (a adminHealthChannels) InvalidateRouteCatalog()               { a.invalidate() }
func (a adminHealthChannels) ChannelModelRaw(channel, id string) (json.RawMessage, error) {
	item, err := a.repo.ChannelModelByID(channel, id)
	if err != nil {
		return nil, err
	}
	return adminHealthModelJSON(*item)
}

// Match the authenticated handler projection, including JSON-hidden tier costs.
type adminHealthPriceTier struct {
	model.ChannelModelPriceTier
	CostPricing model.CreditCostPricing `json:"costPricing"`
}

func adminHealthModelJSON(item model.ChannelModel) (json.RawMessage, error) {
	tiers := make([]adminHealthPriceTier, 0, len(item.PriceTiers))
	for _, tier := range item.PriceTiers {
		tiers = append(tiers, adminHealthPriceTier{ChannelModelPriceTier: tier, CostPricing: tier.CostPricing})
	}
	return json.Marshal(struct {
		model.ChannelModel
		PriceTiers []adminHealthPriceTier `json:"priceTiers"`
	}{ChannelModel: item, PriceTiers: tiers})
}

type adminQuotaAdapter struct {
	locker sync.Locker
	policy func() (platform.RuntimePolicySetting, error)
}

func (a adminQuotaAdapter) ResourceStorageLocker() sync.Locker                    { return a.locker }
func (a adminQuotaAdapter) RuntimePolicy() (platform.RuntimePolicySetting, error) { return a.policy() }

var _ accounts.Store = adminAccountStore{}
var _ defaults.Store = adminDefaultsStore{}
var _ defaults.SeedTx = adminDefaultsTx{}
var _ recording.Store = adminRecordingStore{}
var _ adminstorage.Store = adminStorageStore{}
var _ health.Store = adminHealthStore{}

type adminBoundaryError struct{ cause, target error }

func (e adminBoundaryError) Error() string        { return e.cause.Error() }
func (e adminBoundaryError) Unwrap() error        { return e.cause }
func (e adminBoundaryError) Is(target error) bool { return target == e.target }
