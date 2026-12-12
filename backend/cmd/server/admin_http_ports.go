package main

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin/binding"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type adminHTTP struct{ *bootstrap.Host }

func (h *adminHTTP) Ready() error {
	if h == nil || h.Host == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	return nil
}
func (h *adminHTTP) CurrentUser(cookie string) (*model.User, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.CurrentUser(cookie)
}

// Inspect optional domains at request time; bootstrap publishes them after the
// base Service is created. Do not capture a nil promoted method receiver.
type adminHTTPScope struct {
	*adminHTTP
	available func() bool
}

func (h *adminHTTPScope) Ready() error {
	if h == nil || h.adminHTTP == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if err := h.adminHTTP.Ready(); err != nil {
		return err
	}
	if h.available == nil || !h.available() {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func newAdminHTTPPorts(svc *bootstrap.Host) handler.Step14Ports {
	h := &adminHTTP{Host: svc}
	channels := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.ChannelRuntime != nil }}
	models := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.ModelRuntime != nil }}
	analytics := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AnalyticsApplication != nil }}
	defaults := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AgentDefaultSkills != nil }}
	logins := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AdminLoginLogService != nil }}
	resources := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AdminResourceService != nil }}
	performance := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AdminPerformance != nil }}
	users := &adminHTTPScope{adminHTTP: h, available: func() bool { return svc != nil && svc.AdminAccounts != nil && svc.AdminAuditView != nil }}
	return handler.Step14Ports{
		Analytics:     analytics,
		AgentSkills:   defaults,
		LoginLogs:     logins,
		Settings:      h,
		Storage:       resources,
		AgentWorkers:  h,
		APILogs:       h,
		Channels:      channels,
		Performance:   performance,
		Updates:       h,
		UserGroups:    h,
		Users:         users,
		ChannelModels: channels,
		ChannelOrder:  channels,
		LogicalModels: models,
		ModelCatalog:  models,
		Email:         h,
	}
}
func adminHTTPJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

// Decode with the former typed HTTP binding semantics, confined to this boundary.
func decodeAdminHTTPJSON(raw json.RawMessage, value any, message ...string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		text := err.Error()
		if len(message) != 0 {
			text = message[0]
		}
		return kernel.WrapAppError(400, text, err)
	}
	return nil
}

var _ handler.AnalyticsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminModelPricingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminModelPricings(actor))
}
func (h *adminHTTP) SaveModelPricingRaw(actor *model.User, id string, req service.ModelPricingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.SaveModelPricing(actor, id, req))
}

var _ handler.AgentSkillsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminAgentSkillDefaultsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminAgentSkillDefaults(actor))
}

var _ handler.LoginLogsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminLoginLogsRaw(actor *model.User, query service.LoginLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminLoginLogs(actor, query, page, limit))
}
func (h *adminHTTP) AdminLoginLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminLoginLog(actor, id))
}

var _ handler.SettingsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminOSSSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminOSSSetting(actor))
}
func (h *adminHTTP) UpdateOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.UpdateOSSSetting(actor, req))
}
func (h *adminHTTP) TestAdminOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.StorageApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return adminHTTPJSON(h.Host.TestAdminOSSSetting(actor, req))
}
func (h *adminHTTP) AdminDrawingEngineSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminDrawingEngineSetting(actor))
}
func (h *adminHTTP) UpdateDrawingEngineSettingRaw(actor *model.User, req service.DrawingEngineSetting) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.UpdateDrawingEngineSetting(actor, req))
}

var _ handler.StorageHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) DeleteAdminResourcesRaw(actor *model.User, req service.AdminResourceDeleteRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.DeleteAdminResources(actor, req))
}
func (h *adminHTTP) AdminStorageStatsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminStorageStats(actor))
}
func (h *adminHTTP) AdminResourcePageRaw(actor *model.User, query service.AdminResourceQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminResourcePage(actor, query))
}

var _ handler.AgentWorkersHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminAgentWorkersRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminAgentWorkers(actor))
}

var _ handler.APILogsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminAPICallLogsRaw(actor *model.User, query service.APICallLogQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminAPICallLogs(actor, query))
}

func (h *adminHTTP) AdminAPICallLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminAPICallLog(actor, id))
}
func (h *adminHTTP) AdminQueryFailedVideoTaskRaw(ctx context.Context, actor *model.User, id string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminQueryFailedVideoTask(ctx, actor, id, providerID))
}
func (h *adminHTTP) AdminRecoverVideoByURLRaw(ctx context.Context, actor *model.User, id string, url string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminRecoverVideoByURL(ctx, actor, id, url, providerID))
}
func (h *adminHTTP) AdminRecoverTaskMediaRaw(ctx context.Context, actor *model.User, id string, refundedBilling string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminRecoverTaskMedia(ctx, actor, id, refundedBilling))
}
func (h *adminHTTP) AdminBatchQueryFailedVideoTasksRaw(ctx context.Context, actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminBatchQueryFailedVideoTasks(ctx, actor, ids))
}

var _ handler.ChannelsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminSystemChannelPageRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminSystemChannelPage(actor, query))
}
func (h *adminHTTP) CreateSystemChannelRaw(ctx context.Context, actor *model.User, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.CreateSystemChannel(ctx, actor, req))
}
func (h *adminHTTP) DuplicateSystemChannelRaw(ctx context.Context, actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.DuplicateSystemChannel(ctx, actor, id))
}
func (h *adminHTTP) UpdateSystemChannelRaw(ctx context.Context, actor *model.User, id string, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.UpdateSystemChannel(ctx, actor, id, req))
}

func (h *adminHTTP) ExportSystemChannelsRaw(actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.ExportSystemChannels(actor, ids))
}
func (h *adminHTTP) ImportSystemChannelsRaw(ctx context.Context, actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var decoded service.SystemChannelExport
	if err := decodeAdminHTTPJSON(raw, &decoded); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.ImportSystemChannels(ctx, actor, decoded))
}
func (h *adminHTTP) AdminProviderCatalogRaw(ctx context.Context, actor *model.User, refresh bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminProviderCatalog(ctx, actor, refresh))
}
func (h *adminHTTP) VerifyProviderCatalogKeyRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogVerifyRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.VerifyProviderCatalogKey(ctx, actor, id, req))
}
func (h *adminHTTP) InstallProviderCatalogRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogInstallRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.ProviderCatalogApplication.InstallProviderCatalogRaw(ctx, actor, id, req)
}

var _ handler.PerformanceHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminSystemPerformanceRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminSystemPerformance(ctx, actor))
}
func (h *adminHTTP) ClearAdminRuntimeCacheRaw(ctx context.Context, actor *model.User, req service.AdminCacheClearRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.ClearAdminRuntimeCache(ctx, actor, req))
}

var _ handler.UpdatesHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminUpdateStatusRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUpdateStatus(ctx, actor))
}
func (h *adminHTTP) AdminCheckUpdateRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminCheckUpdate(ctx, actor))
}
func (h *adminHTTP) AdminStartUpdateRaw(ctx context.Context, actor *model.User, targetVersion string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminStartUpdate(ctx, actor, targetVersion))
}
func (h *adminHTTP) AdminRollbackUpdateRaw(ctx context.Context, actor *model.User, reason string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminRollbackUpdate(ctx, actor, reason))
}

var _ handler.UserGroupsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminUserGroupsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUserGroups(actor))
}
func (h *adminHTTP) CreateUserGroupRaw(actor *model.User, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.CreateUserGroup(actor, req))
}
func (h *adminHTTP) UpdateUserGroupRaw(actor *model.User, id string, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.UpdateUserGroup(actor, id, req))
}

var _ handler.UsersHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminUsersRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUsers(actor, query))
}
func (h *adminHTTP) CreateAdminUserRaw(actor *model.User, req service.CreateAdminUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.CreateAdminUser(actor, req))
}
func (h *adminHTTP) AdminReferencesRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminReferences(actor))
}
func (h *adminHTTP) BulkDisableUsersRaw(actor *model.User, req service.BulkDisableUsersRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.BulkDisableUsers(actor, req))
}
func (h *adminHTTP) AdminUserDetailRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUserDetail(actor, id))
}
func (h *adminHTTP) AdminUserLedgerRaw(actor *model.User, id string, entryType string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUserLedger(actor, id, entryType, page, limit))
}
func (h *adminHTTP) AdminUserTasksRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUserTasks(actor, id, page, limit))
}
func (h *adminHTTP) AdminUserAuditEventsRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminUserAuditEvents(actor, id, page, limit))
}
func (h *adminHTTP) UpdateUserRaw(actor *model.User, id string, req service.UpdateUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.UpdateUser(actor, id, req))
}

var _ handler.ChannelModelsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) FetchChannelModelCatalogRaw(ctx context.Context, actor *model.User, req service.ChannelModelsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.FetchChannelModelCatalog(ctx, actor, req))
}

var _ handler.ChannelOrderHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminChannelOrderRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminChannelOrder(actor, id))
}

var _ handler.LogicalModelsHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) PublicLogicalModelsForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.PublicLogicalModelsForUserRaw(actor, raw)
}
func (h *adminHTTP) QuoteLogicalModelRaw(userID string, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.QuoteLogicalModelRaw(userID, id, raw)
}
func (h *adminHTTP) AdminLogicalModelsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.ModelRuntime.AdminLogicalModelsRaw(actor)
}

func (h *adminHTTP) SimulateLogicalModelRouteRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "路由模拟请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.SimulateLogicalModelRouteRaw(actor, id, raw)
}
func (h *adminHTTP) SaveAdminLogicalModelRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "前台模型参数格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.SaveAdminLogicalModelRaw(actor, id, raw)
}

var _ handler.ModelCatalogHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.QuoteChannelModelRaw(userID, raw)
}
func (h *adminHTTP) ModelCatalogForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := decodeAdminHTTPJSON(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Host.ModelRuntime.ModelCatalogForUserRaw(actor, raw)
}

var _ handler.EmailHTTPPort = (*adminHTTP)(nil)

func (h *adminHTTP) AdminEmailLogsRaw(actor *model.User, query service.EmailLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return adminHTTPJSON(h.Host.AdminEmailLogs(actor, query, page, limit))
}

func (h *adminHTTP) UserNotificationSettingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return adminHTTPJSON(h.Host.UserNotificationSettings(actor))
}
func (h *adminHTTP) UpdateUserNotificationSettingsRaw(actor *model.User, enabled bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return adminHTTPJSON(h.Host.UpdateUserNotificationSettings(actor, enabled))
}
