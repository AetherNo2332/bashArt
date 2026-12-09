package main

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin/binding"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type step14HTTP struct{ *service.Service }

func (h *step14HTTP) Ready() error {
	if h == nil || h.Service == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	return nil
}
func (h *step14HTTP) CurrentUser(cookie string) (*model.User, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.CurrentUser(cookie)
}

// Inspect optional domains at request time; bootstrap publishes them after the
// base Service is created. Do not capture a nil promoted method receiver.
type step14HTTPScope struct {
	*step14HTTP
	available func() bool
}

func (h *step14HTTPScope) Ready() error {
	if h == nil || h.step14HTTP == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if err := h.step14HTTP.Ready(); err != nil {
		return err
	}
	if h.available == nil || !h.available() {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func newStep14HTTPPorts(svc *service.Service) handler.Step14Ports {
	h := &step14HTTP{Service: svc}
	channels := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.ChannelRuntime != nil }}
	models := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.ModelRuntime != nil }}
	analytics := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AnalyticsApplication != nil }}
	defaults := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AgentDefaultSkills != nil }}
	logins := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AdminLoginLogService != nil }}
	resources := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AdminResourceService != nil }}
	performance := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AdminPerformance != nil }}
	users := &step14HTTPScope{step14HTTP: h, available: func() bool { return svc != nil && svc.AdminAccounts != nil && svc.AdminAuditView != nil }}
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
func step14JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

// Decode with the former typed HTTP binding semantics, confined to this boundary.
func step14Decode(raw json.RawMessage, value any, message ...string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		text := err.Error()
		if len(message) != 0 {
			text = message[0]
		}
		return kernel.WrapAppError(400, text, err)
	}
	return nil
}

var _ handler.AnalyticsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminModelPricingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminModelPricings(actor))
}
func (h *step14HTTP) SaveModelPricingRaw(actor *model.User, id string, req service.ModelPricingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.SaveModelPricing(actor, id, req))
}

var _ handler.AgentSkillsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminAgentSkillDefaultsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminAgentSkillDefaults(actor))
}

var _ handler.LoginLogsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminLoginLogsRaw(actor *model.User, query service.LoginLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminLoginLogs(actor, query, page, limit))
}
func (h *step14HTTP) AdminLoginLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminLoginLog(actor, id))
}

var _ handler.SettingsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminOSSSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminOSSSetting(actor))
}
func (h *step14HTTP) UpdateOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.UpdateOSSSetting(actor, req))
}
func (h *step14HTTP) TestAdminOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.StorageApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return step14JSON(h.Service.TestAdminOSSSetting(actor, req))
}
func (h *step14HTTP) AdminDrawingEngineSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminDrawingEngineSetting(actor))
}
func (h *step14HTTP) UpdateDrawingEngineSettingRaw(actor *model.User, req service.DrawingEngineSetting) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.UpdateDrawingEngineSetting(actor, req))
}

var _ handler.StorageHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) DeleteAdminResourcesRaw(actor *model.User, req service.AdminResourceDeleteRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.DeleteAdminResources(actor, req))
}
func (h *step14HTTP) AdminStorageStatsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminStorageStats(actor))
}
func (h *step14HTTP) AdminResourcePageRaw(actor *model.User, query service.AdminResourceQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminResourcePage(actor, query))
}

var _ handler.AgentWorkersHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminAgentWorkersRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminAgentWorkers(actor))
}

var _ handler.APILogsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminAPICallLogsRaw(actor *model.User, query service.APICallLogQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminAPICallLogs(actor, query))
}

func (h *step14HTTP) AdminAPICallLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminAPICallLog(actor, id))
}
func (h *step14HTTP) AdminQueryFailedVideoTaskRaw(ctx context.Context, actor *model.User, id string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminQueryFailedVideoTask(ctx, actor, id, providerID))
}
func (h *step14HTTP) AdminRecoverVideoByURLRaw(ctx context.Context, actor *model.User, id string, url string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminRecoverVideoByURL(ctx, actor, id, url, providerID))
}
func (h *step14HTTP) AdminRecoverTaskMediaRaw(ctx context.Context, actor *model.User, id string, refundedBilling string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminRecoverTaskMedia(ctx, actor, id, refundedBilling))
}
func (h *step14HTTP) AdminBatchQueryFailedVideoTasksRaw(ctx context.Context, actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminBatchQueryFailedVideoTasks(ctx, actor, ids))
}

var _ handler.ChannelsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminSystemChannelPageRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminSystemChannelPage(actor, query))
}
func (h *step14HTTP) CreateSystemChannelRaw(ctx context.Context, actor *model.User, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.CreateSystemChannel(ctx, actor, req))
}
func (h *step14HTTP) DuplicateSystemChannelRaw(ctx context.Context, actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.DuplicateSystemChannel(ctx, actor, id))
}
func (h *step14HTTP) UpdateSystemChannelRaw(ctx context.Context, actor *model.User, id string, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.UpdateSystemChannel(ctx, actor, id, req))
}

func (h *step14HTTP) ExportSystemChannelsRaw(actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.ExportSystemChannels(actor, ids))
}
func (h *step14HTTP) ImportSystemChannelsRaw(ctx context.Context, actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var decoded service.SystemChannelExport
	if err := step14Decode(raw, &decoded); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.ImportSystemChannels(ctx, actor, decoded))
}
func (h *step14HTTP) AdminProviderCatalogRaw(ctx context.Context, actor *model.User, refresh bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminProviderCatalog(ctx, actor, refresh))
}
func (h *step14HTTP) VerifyProviderCatalogKeyRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogVerifyRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.VerifyProviderCatalogKey(ctx, actor, id, req))
}
func (h *step14HTTP) InstallProviderCatalogRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogInstallRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.ProviderCatalogApplication.InstallProviderCatalogRaw(ctx, actor, id, req)
}

var _ handler.PerformanceHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminSystemPerformanceRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminSystemPerformance(ctx, actor))
}
func (h *step14HTTP) ClearAdminRuntimeCacheRaw(ctx context.Context, actor *model.User, req service.AdminCacheClearRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.ClearAdminRuntimeCache(ctx, actor, req))
}

var _ handler.UpdatesHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminUpdateStatusRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUpdateStatus(ctx, actor))
}
func (h *step14HTTP) AdminCheckUpdateRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminCheckUpdate(ctx, actor))
}
func (h *step14HTTP) AdminStartUpdateRaw(ctx context.Context, actor *model.User, targetVersion string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminStartUpdate(ctx, actor, targetVersion))
}
func (h *step14HTTP) AdminRollbackUpdateRaw(ctx context.Context, actor *model.User, reason string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminRollbackUpdate(ctx, actor, reason))
}

var _ handler.UserGroupsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminUserGroupsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUserGroups(actor))
}
func (h *step14HTTP) CreateUserGroupRaw(actor *model.User, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.CreateUserGroup(actor, req))
}
func (h *step14HTTP) UpdateUserGroupRaw(actor *model.User, id string, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.UpdateUserGroup(actor, id, req))
}

var _ handler.UsersHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminUsersRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUsers(actor, query))
}
func (h *step14HTTP) CreateAdminUserRaw(actor *model.User, req service.CreateAdminUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.CreateAdminUser(actor, req))
}
func (h *step14HTTP) AdminReferencesRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminReferences(actor))
}
func (h *step14HTTP) BulkDisableUsersRaw(actor *model.User, req service.BulkDisableUsersRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.BulkDisableUsers(actor, req))
}
func (h *step14HTTP) AdminUserDetailRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUserDetail(actor, id))
}
func (h *step14HTTP) AdminUserLedgerRaw(actor *model.User, id string, entryType string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUserLedger(actor, id, entryType, page, limit))
}
func (h *step14HTTP) AdminUserTasksRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUserTasks(actor, id, page, limit))
}
func (h *step14HTTP) AdminUserAuditEventsRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminUserAuditEvents(actor, id, page, limit))
}
func (h *step14HTTP) UpdateUserRaw(actor *model.User, id string, req service.UpdateUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.UpdateUser(actor, id, req))
}

var _ handler.ChannelModelsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) FetchChannelModelCatalogRaw(ctx context.Context, actor *model.User, req service.ChannelModelsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.FetchChannelModelCatalog(ctx, actor, req))
}

var _ handler.ChannelOrderHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminChannelOrderRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminChannelOrder(actor, id))
}

var _ handler.LogicalModelsHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) PublicLogicalModelsForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.PublicLogicalModelsForUserRaw(actor, raw)
}
func (h *step14HTTP) QuoteLogicalModelRaw(userID string, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.QuoteLogicalModelRaw(userID, id, raw)
}
func (h *step14HTTP) AdminLogicalModelsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.ModelRuntime.AdminLogicalModelsRaw(actor)
}

func (h *step14HTTP) SimulateLogicalModelRouteRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "路由模拟请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.SimulateLogicalModelRouteRaw(actor, id, raw)
}
func (h *step14HTTP) SaveAdminLogicalModelRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "前台模型参数格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.SaveAdminLogicalModelRaw(actor, id, raw)
}

var _ handler.ModelCatalogHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.QuoteChannelModelRaw(userID, raw)
}
func (h *step14HTTP) ModelCatalogForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := step14Decode(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.ModelCatalogForUserRaw(actor, raw)
}

var _ handler.EmailHTTPPort = (*step14HTTP)(nil)

func (h *step14HTTP) AdminEmailLogsRaw(actor *model.User, query service.EmailLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step14JSON(h.Service.AdminEmailLogs(actor, query, page, limit))
}

func (h *step14HTTP) UserNotificationSettingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return step14JSON(h.Service.UserNotificationSettings(actor))
}
func (h *step14HTTP) UpdateUserNotificationSettingsRaw(actor *model.User, enabled bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return step14JSON(h.Service.UpdateUserNotificationSettings(actor, enabled))
}
