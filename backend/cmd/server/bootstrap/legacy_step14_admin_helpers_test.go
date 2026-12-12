package bootstrap

import (
	"context"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/health"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/systeminfo"
)

// Legacy app tests refer to the old DTO names. These aliases are test-only;
// production consumers use the owning domain directly.
type AgentSkillDefaultItem = defaults.AgentSkillDefaultItem
type AgentSkillDefaultsViewItem = defaults.AgentSkillDefaultsViewItem
type AgentSkillDefaultsView = defaults.AgentSkillDefaultsView
type AgentSkillDefaultsSummary = defaults.AgentSkillDefaultsSummary
type AgentSkillDefaultsSummaryItem = defaults.AgentSkillDefaultsSummaryItem
type AdminUserDetail = channeladmin.AdminUserDetail
type AdminTaskPage = channeladmin.AdminTaskPage
type AdminAuditPage = channeladmin.AdminAuditPage
type AdminChannelModelHealth = health.AdminChannelModelHealth
type AdminChannelModelHealthReport = health.AdminChannelModelHealthReport
type LoginLogQuery = loginadmin.LoginLogQuery
type LoginLogPage = loginadmin.LoginLogPage
type AdminResourceQuery = adminstorage.AdminResourceQuery
type AdminStorageResourceView = adminstorage.AdminStorageResourceView
type AdminResourcePage = adminstorage.AdminResourcePage
type AdminStorageStats = adminstorage.AdminStorageStats
type AdminResourceDeleteRequest = adminstorage.AdminResourceDeleteRequest
type AdminResourceReferenceView = adminstorage.AdminResourceReferenceView
type AdminResourceDeleteBlocked = adminstorage.AdminResourceDeleteBlocked
type AdminResourceDeleteResult = adminstorage.AdminResourceDeleteResult
type AdminSystemPerformance = systeminfo.AdminSystemPerformance
type SystemPerformanceHost = systeminfo.SystemPerformanceHost
type SystemPerformanceMemory = systeminfo.SystemPerformanceMemory
type SystemPerformanceDisk = systeminfo.SystemPerformanceDisk
type SystemPerformanceRedis = systeminfo.SystemPerformanceRedis
type SystemPerformanceRedisPool = systeminfo.SystemPerformanceRedisPool
type SystemPerformanceCacheGroup = systeminfo.SystemPerformanceCacheGroup
type AdminCacheClearRequest = systeminfo.AdminCacheClearRequest
type AdminCacheClearGroupResult = systeminfo.AdminCacheClearGroupResult
type AdminCacheClearResult = systeminfo.AdminCacheClearResult
type UpdateManager = updateadmin.UpdateManager
type CreateAdminUserRequest = channeladmin.CreateAdminUserRequest
type UpdateUserRequest = channeladmin.UpdateUserRequest
type BulkDisableUsersRequest = channeladmin.BulkDisableUsersRequest
type AdminUserPage = channeladmin.AdminUserPage
type APICallLogQuery = analytics.LogQuery
type APICallLogPage = analytics.LogPage

const canvasToolsGuideSkillID = defaults.CanvasToolsGuideSkillID
const previsWorldGuideSkillID = defaults.PrevisWorldGuideSkillID
const maxAdminResourceDeleteCount = 100

var buildAdminChannelModelHealth = health.BuildReport
var normalizeAdminResourceQuery = adminstorage.NormalizeQuery
var normalizeAdminResourceDeleteIDs = adminstorage.NormalizeDeleteIDs
var supportedResourceDeleteProvider = adminstorage.SupportedResourceDeleteProvider
var normalizedResourceProvider = adminstorage.NormalizedResourceProvider
var readyResourceBytes = adminstorage.ReadyResourceBytes
var collectSystemDisk = systeminfo.CollectDisk
var runtimeCacheDefinitions = systeminfo.CacheDefinitions()

func adminResourceReferences(v repository.ResourceReferenceSnapshot, resources []model.Resource) map[string][]adminstorage.AdminResourceReferenceView {
	snapshot := adminstorage.ResourceReferenceSnapshot{Documents: make([]adminstorage.ResourceReferenceDocument, len(v.Documents)), Direct: make([]adminstorage.ResourceDirectReference, len(v.Direct))}
	for i, t := range v.Documents {
		snapshot.Documents[i] = adminstorage.ResourceReferenceDocument(t)
	}
	for i, t := range v.Direct {
		snapshot.Direct[i] = adminstorage.ResourceDirectReference(t)
	}
	result := make(map[string][]adminstorage.AdminResourceReferenceView)
	for _, group := range adminstorage.ResourceReferences(snapshot, resources) {
		result[group.ResourceID] = group.References
	}
	return result
}
func (s *Host) collectRedisPerformance(ctx context.Context) systeminfo.SystemPerformanceRedis {
	return step14TestAdminCoordinator{source: s.PlatformCoordinator()}.Snapshot(ctx)
}

// These bridges keep original same-package app tests exercising the actual
// domain owners after their methods moved behind Runtime.
func (s *Host) encryptSystemChannelSecrets(channel *model.ModelChannel) error {
	if s == nil || s.ChannelRuntime == nil || s.ChannelRuntime.Legacy == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return s.ChannelRuntime.Legacy.EncryptSystemChannelSecrets(channel)
}
func (s *Host) decryptSystemChannelSecrets(channel *model.ModelChannel) error {
	if s == nil || s.ChannelRuntime == nil || s.ChannelRuntime.Legacy == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return s.ChannelRuntime.Legacy.DecryptSystemChannelSecrets(channel)
}
func normalizeAdminChannelModelDeleteIDs(values []string) ([]string, error) {
	return channeladmin.NormalizeAdminChannelModelDeleteIDs(values)
}
func (s *Host) decorateAPICallLogs(logs []model.ApiCallLog) error {
	if s == nil || s.repo == nil {
		return analytics.ErrUnavailable
	}
	domain := s.AnalyticsApplication
	if domain == nil {
		var err error
		domain, err = newAdminFixtureAnalyticsRuntime(s.repo, s)
		if err != nil {
			return err
		}
	}
	return domain.DecorateAPICallLogs(logs)
}
