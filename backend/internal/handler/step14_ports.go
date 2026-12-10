package handler

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type AnalyticsHTTPPort interface {
	CurrentUserReader
	AdminAnalytics(actor *model.User, query service.AnalyticsQuery) (*analytics.Overview, error)
	AdminAnalyticsCSV(actor *model.User, query service.AnalyticsQuery) ([]byte, error)
	AdminModelPricingsRaw(actor *model.User) (json.RawMessage, error)
	SaveModelPricingRaw(actor *model.User, id string, req service.ModelPricingRequest) (json.RawMessage, error)
	DeleteModelPricing(actor *model.User, id string) error
}

type AgentSkillsHTTPPort interface {
	CurrentUserReader
	AdminAgentSkillDefaultsRaw(actor *model.User) (json.RawMessage, error)
	ReplaceAgentSkillDefaults(actor *model.User, revision int64, items []service.AgentSkillDefaultItem) (int64, error)
}

type LoginLogsHTTPPort interface {
	CurrentUserReader
	RequireAdmin(actor *model.User) error
	AdminLoginLogsRaw(actor *model.User, query service.LoginLogQuery, page int, limit int) (json.RawMessage, error)
	AdminLoginLogRaw(actor *model.User, id string) (json.RawMessage, error)
}

type SettingsHTTPPort interface {
	CurrentUserReader
	AdminOSSSettingRaw(actor *model.User) (json.RawMessage, error)
	UpdateOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error)
	TestAdminOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error)
	AdminDrawingEngineSettingRaw(actor *model.User) (json.RawMessage, error)
	UpdateDrawingEngineSettingRaw(actor *model.User, req service.DrawingEngineSetting) (json.RawMessage, error)
}

type StorageHTTPPort interface {
	CurrentUserReader
	DeleteAdminResourcesRaw(actor *model.User, req service.AdminResourceDeleteRequest) (json.RawMessage, error)
	AdminStorageStatsRaw(actor *model.User) (json.RawMessage, error)
	AdminResourcePageRaw(actor *model.User, query service.AdminResourceQuery) (json.RawMessage, error)
	PrepareResourceDeliveryAsAdmin(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error)
}

type AgentWorkersHTTPPort interface {
	CurrentUserReader
	AdminAgentWorkersRaw(actor *model.User) (json.RawMessage, error)
	AdminProvisionAgentWorker(actor *model.User, id string, userID string) (string, error)
	AdminRevokeAgentWorker(actor *model.User, id string) error
}

type APILogsHTTPPort interface {
	CurrentUserReader
	AdminAPICallLogsRaw(actor *model.User, query service.APICallLogQuery) (json.RawMessage, error)
	PrepareAdminAPICallLogMediaDelivery(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error)
	AdminAPICallLogRaw(actor *model.User, id string) (json.RawMessage, error)
	AdminQueryFailedVideoTaskRaw(ctx context.Context, actor *model.User, id string, providerID string) (json.RawMessage, error)
	AdminRecoverVideoByURLRaw(ctx context.Context, actor *model.User, id string, url string, providerID string) (json.RawMessage, error)
	AdminRecoverTaskMediaRaw(ctx context.Context, actor *model.User, id string, refundedBilling string) (json.RawMessage, error)
	AdminBatchQueryFailedVideoTasksRaw(ctx context.Context, actor *model.User, ids []string) (json.RawMessage, error)
	AdminAPICallLogsCSV(actor *model.User, query service.APICallLogQuery) ([]byte, error)
}

type ChannelsHTTPPort interface {
	CurrentUserReader
	AdminSystemChannelPageRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error)
	CreateSystemChannelRaw(ctx context.Context, actor *model.User, req service.ChannelRequest) (json.RawMessage, error)
	DuplicateSystemChannelRaw(ctx context.Context, actor *model.User, id string) (json.RawMessage, error)
	UpdateSystemChannelRaw(ctx context.Context, actor *model.User, id string, req service.ChannelRequest) (json.RawMessage, error)
	DeleteSystemChannel(ctx context.Context, actor *model.User, id string) error
	ExportSystemChannelsRaw(actor *model.User, ids []string) (json.RawMessage, error)
	ImportSystemChannelsRaw(ctx context.Context, actor *model.User, raw json.RawMessage) (json.RawMessage, error)
	AdminProviderCatalogRaw(ctx context.Context, actor *model.User, refresh bool) (json.RawMessage, error)
	VerifyProviderCatalogKeyRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogVerifyRequest) (json.RawMessage, error)
	InstallProviderCatalogRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogInstallRequest) (json.RawMessage, error)
}

type PerformanceHTTPPort interface {
	CurrentUserReader
	AdminSystemPerformanceRaw(ctx context.Context, actor *model.User) (json.RawMessage, error)
	ClearAdminRuntimeCacheRaw(ctx context.Context, actor *model.User, req service.AdminCacheClearRequest) (json.RawMessage, error)
}

type UpdatesHTTPPort interface {
	CurrentUserReader
	AdminUpdateStatusRaw(ctx context.Context, actor *model.User) (json.RawMessage, error)
	AdminCheckUpdateRaw(ctx context.Context, actor *model.User) (json.RawMessage, error)
	AdminStartUpdateRaw(ctx context.Context, actor *model.User, targetVersion string) (json.RawMessage, error)
	AdminRollbackUpdateRaw(ctx context.Context, actor *model.User, reason string) (json.RawMessage, error)
}

type UserGroupsHTTPPort interface {
	CurrentUserReader
	AdminUserGroupsRaw(actor *model.User) (json.RawMessage, error)
	CreateUserGroupRaw(actor *model.User, req service.UserGroupRequest) (json.RawMessage, error)
	UpdateUserGroupRaw(actor *model.User, id string, req service.UserGroupRequest) (json.RawMessage, error)
	DeleteUserGroup(actor *model.User, id string) error
}

type UsersHTTPPort interface {
	CurrentUserReader
	AdminUsersRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error)
	CreateAdminUserRaw(actor *model.User, req service.CreateAdminUserRequest) (json.RawMessage, error)
	AdminReferencesRaw(actor *model.User) (json.RawMessage, error)
	BulkDisableUsersRaw(actor *model.User, req service.BulkDisableUsersRequest) (json.RawMessage, error)
	AdminUserDetailRaw(actor *model.User, id string) (json.RawMessage, error)
	AdminUserLedgerRaw(actor *model.User, id string, entryType string, page int, limit int) (json.RawMessage, error)
	AdminUserTasksRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error)
	AdminUserAuditEventsRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error)
	UpdateUserRaw(actor *model.User, id string, req service.UpdateUserRequest) (json.RawMessage, error)
	DeleteUser(actor *model.User, id string) error
}

type ChannelModelsHTTPPort interface {
	CurrentUserReader
	FetchChannelModelCatalogRaw(ctx context.Context, actor *model.User, req service.ChannelModelsRequest) (json.RawMessage, error)
}

type ChannelOrderHTTPPort interface {
	CurrentUserReader
	AdminChannelOrderRaw(actor *model.User, id string) (json.RawMessage, error)
	SaveAdminChannelOrder(actor *model.User, id string, req service.ChannelOrderRequest) error
}

type LogicalModelsHTTPPort interface {
	CurrentUserReader
	PublicLogicalModelsForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error)
	QuoteLogicalModelRaw(userID string, id string, raw json.RawMessage) (json.RawMessage, error)
	AdminLogicalModelsRaw(actor *model.User) (json.RawMessage, error)
	DeleteAdminLogicalModel(actor *model.User, id string) error
	SimulateLogicalModelRouteRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error)
	SaveAdminLogicalModelRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error)
}

type ModelCatalogHTTPPort interface {
	CurrentUserReader
	QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error)
	ModelCatalogForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error)
}

type EmailHTTPPort interface {
	CurrentUserReader
	AdminEmailLogsRaw(actor *model.User, query service.EmailLogQuery, page int, limit int) (json.RawMessage, error)
	SendTestEmail(actor *model.User, recipient string) error
	UserNotificationSettingsRaw(actor *model.User) (json.RawMessage, error)
	UpdateUserNotificationSettingsRaw(actor *model.User, enabled bool) (json.RawMessage, error)
}

type Step14Ports struct {
	Analytics     AnalyticsHTTPPort
	AgentSkills   AgentSkillsHTTPPort
	LoginLogs     LoginLogsHTTPPort
	Settings      SettingsHTTPPort
	Storage       StorageHTTPPort
	AgentWorkers  AgentWorkersHTTPPort
	APILogs       APILogsHTTPPort
	Channels      ChannelsHTTPPort
	Performance   PerformanceHTTPPort
	Updates       UpdatesHTTPPort
	UserGroups    UserGroupsHTTPPort
	Users         UsersHTTPPort
	ChannelModels ChannelModelsHTTPPort
	ChannelOrder  ChannelOrderHTTPPort
	LogicalModels LogicalModelsHTTPPort
	ModelCatalog  ModelCatalogHTTPPort
	Email         EmailHTTPPort
}

func step14PortError(port any) error {
	if arkPortMissing(port) {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if ready, ok := port.(interface{ Ready() error }); ok {
		return ready.Ready()
	}
	return nil
}

func step14PortGuard(port any) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := step14PortError(port); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Next()
	}
}
