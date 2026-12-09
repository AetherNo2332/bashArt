package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type testStep14HTTP struct{ *service.Service }

func (h *testStep14HTTP) Ready() error {
	if h == nil || h.Service == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	return nil
}
func (h *testStep14HTTP) modelReady() error {
	if err := h.Ready(); err != nil {
		return err
	}
	if h.Service.ModelRuntime == nil {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func (h *testStep14HTTP) CurrentUser(cookie string) (*model.User, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.CurrentUser(cookie)
}
func testStep14HTTPPorts(svc *service.Service) Step14Ports {
	return step14PortsForTest(&testStep14HTTP{Service: svc})
}

type step14AllTestPorts interface {
	AnalyticsHTTPPort
	AgentSkillsHTTPPort
	LoginLogsHTTPPort
	SettingsHTTPPort
	StorageHTTPPort
	AgentWorkersHTTPPort
	APILogsHTTPPort
	ChannelsHTTPPort
	PerformanceHTTPPort
	UpdatesHTTPPort
	UserGroupsHTTPPort
	UsersHTTPPort
	ChannelModelsHTTPPort
	ChannelOrderHTTPPort
	LogicalModelsHTTPPort
	ModelCatalogHTTPPort
	EmailHTTPPort
}

func step14PortsForTest(h step14AllTestPorts) Step14Ports {
	return Step14Ports{
		Analytics:     h,
		AgentSkills:   h,
		LoginLogs:     h,
		Settings:      h,
		Storage:       h,
		AgentWorkers:  h,
		APILogs:       h,
		Channels:      h,
		Performance:   h,
		Updates:       h,
		UserGroups:    h,
		Users:         h,
		ChannelModels: h,
		ChannelOrder:  h,
		LogicalModels: h,
		ModelCatalog:  h,
		Email:         h,
	}
}
func testStep14JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

// Decode with the former typed HTTP binding semantics, confined to this boundary.
func testStep14Decode(raw json.RawMessage, value any, message ...string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		text := err.Error()
		if len(message) != 0 {
			text = message[0]
		}
		return kernel.WrapAppError(400, text, err)
	}
	return nil
}

var _ AnalyticsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminModelPricingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminModelPricings(actor))
}
func (h *testStep14HTTP) SaveModelPricingRaw(actor *model.User, id string, req service.ModelPricingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.SaveModelPricing(actor, id, req))
}

var _ AgentSkillsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminAgentSkillDefaultsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminAgentSkillDefaults(actor))
}

var _ LoginLogsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminLoginLogsRaw(actor *model.User, query service.LoginLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminLoginLogs(actor, query, page, limit))
}
func (h *testStep14HTTP) AdminLoginLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminLoginLog(actor, id))
}

var _ SettingsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminOSSSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminOSSSetting(actor))
}
func (h *testStep14HTTP) UpdateOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.UpdateOSSSetting(actor, req))
}
func (h *testStep14HTTP) TestAdminOSSSettingRaw(actor *model.User, req service.OSSSettingRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.StorageApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return testStep14JSON(h.Service.TestAdminOSSSetting(actor, req))
}
func (h *testStep14HTTP) AdminDrawingEngineSettingRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminDrawingEngineSetting(actor))
}
func (h *testStep14HTTP) UpdateDrawingEngineSettingRaw(actor *model.User, req service.DrawingEngineSetting) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.UpdateDrawingEngineSetting(actor, req))
}

var _ StorageHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) DeleteAdminResourcesRaw(actor *model.User, req service.AdminResourceDeleteRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.DeleteAdminResources(actor, req))
}
func (h *testStep14HTTP) AdminStorageStatsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminStorageStats(actor))
}
func (h *testStep14HTTP) AdminResourcePageRaw(actor *model.User, query service.AdminResourceQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminResourcePage(actor, query))
}

var _ AgentWorkersHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminAgentWorkersRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminAgentWorkers(actor))
}

var _ APILogsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminAPICallLogsRaw(actor *model.User, query service.APICallLogQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminAPICallLogs(actor, query))
}

func (h *testStep14HTTP) AdminAPICallLogRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminAPICallLog(actor, id))
}
func (h *testStep14HTTP) AdminQueryFailedVideoTaskRaw(ctx context.Context, actor *model.User, id string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminQueryFailedVideoTask(ctx, actor, id, providerID))
}
func (h *testStep14HTTP) AdminRecoverVideoByURLRaw(ctx context.Context, actor *model.User, id string, url string, providerID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminRecoverVideoByURL(ctx, actor, id, url, providerID))
}
func (h *testStep14HTTP) AdminRecoverTaskMediaRaw(ctx context.Context, actor *model.User, id string, refundedBilling string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminRecoverTaskMedia(ctx, actor, id, refundedBilling))
}
func (h *testStep14HTTP) AdminBatchQueryFailedVideoTasksRaw(ctx context.Context, actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminBatchQueryFailedVideoTasks(ctx, actor, ids))
}

var _ ChannelsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminSystemChannelPageRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminSystemChannelPage(actor, query))
}
func (h *testStep14HTTP) CreateSystemChannelRaw(ctx context.Context, actor *model.User, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.CreateSystemChannel(ctx, actor, req))
}
func (h *testStep14HTTP) DuplicateSystemChannelRaw(ctx context.Context, actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.DuplicateSystemChannel(ctx, actor, id))
}
func (h *testStep14HTTP) UpdateSystemChannelRaw(ctx context.Context, actor *model.User, id string, req service.ChannelRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.UpdateSystemChannel(ctx, actor, id, req))
}

func (h *testStep14HTTP) ExportSystemChannelsRaw(actor *model.User, ids []string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.ExportSystemChannels(actor, ids))
}
func (h *testStep14HTTP) ImportSystemChannelsRaw(ctx context.Context, actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var decoded service.SystemChannelExport
	if err := testStep14Decode(raw, &decoded); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.ImportSystemChannels(ctx, actor, decoded))
}
func (h *testStep14HTTP) AdminProviderCatalogRaw(ctx context.Context, actor *model.User, refresh bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminProviderCatalog(ctx, actor, refresh))
}
func (h *testStep14HTTP) VerifyProviderCatalogKeyRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogVerifyRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.VerifyProviderCatalogKey(ctx, actor, id, req))
}
func (h *testStep14HTTP) InstallProviderCatalogRaw(ctx context.Context, actor *model.User, id string, req service.ProviderCatalogInstallRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.ProviderCatalogApplication.InstallProviderCatalogRaw(ctx, actor, id, req)
}

var _ PerformanceHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminSystemPerformanceRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminSystemPerformance(ctx, actor))
}
func (h *testStep14HTTP) ClearAdminRuntimeCacheRaw(ctx context.Context, actor *model.User, req service.AdminCacheClearRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.ClearAdminRuntimeCache(ctx, actor, req))
}

var _ UpdatesHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminUpdateStatusRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUpdateStatus(ctx, actor))
}
func (h *testStep14HTTP) AdminCheckUpdateRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminCheckUpdate(ctx, actor))
}
func (h *testStep14HTTP) AdminStartUpdateRaw(ctx context.Context, actor *model.User, targetVersion string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminStartUpdate(ctx, actor, targetVersion))
}
func (h *testStep14HTTP) AdminRollbackUpdateRaw(ctx context.Context, actor *model.User, reason string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminRollbackUpdate(ctx, actor, reason))
}

var _ UserGroupsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminUserGroupsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUserGroups(actor))
}
func (h *testStep14HTTP) CreateUserGroupRaw(actor *model.User, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.CreateUserGroup(actor, req))
}
func (h *testStep14HTTP) UpdateUserGroupRaw(actor *model.User, id string, req service.UserGroupRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.UpdateUserGroup(actor, id, req))
}

var _ UsersHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminUsersRaw(actor *model.User, query service.AdminListQuery) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUsers(actor, query))
}
func (h *testStep14HTTP) CreateAdminUserRaw(actor *model.User, req service.CreateAdminUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.CreateAdminUser(actor, req))
}
func (h *testStep14HTTP) AdminReferencesRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminReferences(actor))
}
func (h *testStep14HTTP) BulkDisableUsersRaw(actor *model.User, req service.BulkDisableUsersRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.BulkDisableUsers(actor, req))
}
func (h *testStep14HTTP) AdminUserDetailRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUserDetail(actor, id))
}
func (h *testStep14HTTP) AdminUserLedgerRaw(actor *model.User, id string, entryType string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUserLedger(actor, id, entryType, page, limit))
}
func (h *testStep14HTTP) AdminUserTasksRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUserTasks(actor, id, page, limit))
}
func (h *testStep14HTTP) AdminUserAuditEventsRaw(actor *model.User, id string, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminUserAuditEvents(actor, id, page, limit))
}
func (h *testStep14HTTP) UpdateUserRaw(actor *model.User, id string, req service.UpdateUserRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.UpdateUser(actor, id, req))
}

var _ ChannelModelsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) FetchChannelModelCatalogRaw(ctx context.Context, actor *model.User, req service.ChannelModelsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.FetchChannelModelCatalog(ctx, actor, req))
}

var _ ChannelOrderHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminChannelOrderRaw(actor *model.User, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminChannelOrder(actor, id))
}

var _ LogicalModelsHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) PublicLogicalModelsForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.PublicLogicalModelsForUserRaw(actor, raw)
}
func (h *testStep14HTTP) QuoteLogicalModelRaw(userID string, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.QuoteLogicalModelRaw(userID, id, raw)
}
func (h *testStep14HTTP) AdminLogicalModelsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	return h.Service.ModelRuntime.AdminLogicalModelsRaw(actor)
}

func (h *testStep14HTTP) SimulateLogicalModelRouteRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "路由模拟请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.SimulateLogicalModelRouteRaw(actor, id, raw)
}
func (h *testStep14HTTP) SaveAdminLogicalModelRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "前台模型参数格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.SaveAdminLogicalModelRaw(actor, id, raw)
}

var _ ModelCatalogHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "模型报价请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.QuoteChannelModelRaw(userID, raw)
}
func (h *testStep14HTTP) ModelCatalogForUserRaw(actor *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.modelReady(); err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		var validated json.RawMessage
		if err := testStep14Decode(raw, &validated, "模型能力请求格式错误"); err != nil {
			return nil, err
		}
	}
	return h.Service.ModelRuntime.ModelCatalogForUserRaw(actor, raw)
}

var _ EmailHTTPPort = (*testStep14HTTP)(nil)

func (h *testStep14HTTP) AdminEmailLogsRaw(actor *model.User, query service.EmailLogQuery, page int, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep14JSON(h.Service.AdminEmailLogs(actor, query, page, limit))
}

func (h *testStep14HTTP) UserNotificationSettingsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return testStep14JSON(h.Service.UserNotificationSettings(actor))
}
func (h *testStep14HTTP) UpdateUserNotificationSettingsRaw(actor *model.User, enabled bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.BillingApplication == nil {
		return nil, kernel.NewAppError(503, "领域服务未配置")
	}
	return testStep14JSON(h.Service.UpdateUserNotificationSettings(actor, enabled))
}

func step14RegisterTestRoutes(r *gin.RouterGroup, p Step14Ports) {
	RegisterAdminAnalyticsRoutes(r, p.Analytics)
	RegisterAdminAgentSkillDefaultsRoutes(r, p.AgentSkills)
	registerAdminLoginLogRoutes(r, p.LoginLogs)
	registerAdminSettingRoutes(r, p.Settings)
	RegisterAdminStorageRoutes(r, p.Storage)
	RegisterAdminAgentWorkerRoutes(r, p.AgentWorkers)
	registerAdminAPILogRoutes(r, p.APILogs)
	registerAdminChannelRoutes(r, p.Channels)
	RegisterAdminSystemPerformanceRoutes(r, p.Performance)
	RegisterAdminUpdateRoutes(r, p.Updates)
	registerAdminUserGroupRoutes(r, p.UserGroups)
	registerAdminUserRoutes(r, p.Users)
	RegisterChannelModelRoutes(r, p.ChannelModels, nil)
	registerChannelOrderRoutes(r, p.ChannelOrder)
	RegisterLogicalModelRoutes(r, p.LogicalModels)
	RegisterModelCatalogRoutes(r, p.ModelCatalog)
	registerEmailRoutes(r, p.Email)
}

func step14AssertRouteStatus(t *testing.T, p Step14Ports, status int) {
	t.Helper()
	router := gin.New()
	step14RegisterTestRoutes(router.Group("/api"), p)
	for _, route := range router.Routes() {
		path := strings.Split(route.Path, "/")
		for i, part := range path {
			if strings.HasPrefix(part, ":") {
				path[i] = "sample"
			}
		}
		req := httptest.NewRequest(route.Method, strings.Join(path, "/"), strings.NewReader(`{"broken"`))
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != status {
			t.Errorf("%s %s: got %d %s, want %d", route.Method, route.Path, recorder.Code, recorder.Body, status)
		}
	}
}

func TestStep14PortsMissingDependenciesFailClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name  string
		ports Step14Ports
	}{
		{"nil", Step14Ports{}},
		{"typed nil", step14PortsForTest((*testStep14HTTP)(nil))},
		{"missing service", testStep14HTTPPorts(nil)},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) { step14AssertRouteStatus(t, item.ports, http.StatusServiceUnavailable) })
	}
}

type step14DeniedHTTP struct {
	*testStep14HTTP
	calls int
}

func (h *step14DeniedHTTP) Ready() error { return nil }
func (h *step14DeniedHTTP) CurrentUser(string) (*model.User, error) {
	h.calls++
	return nil, kernel.Unauthorized("identity denied")
}

func TestStep14PortsAuthenticateBeforeBindingAndBusiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	port := &step14DeniedHTTP{}
	step14AssertRouteStatus(t, step14PortsForTest(port), http.StatusUnauthorized)
	if port.calls == 0 {
		t.Fatal("identity was not called")
	}
}

func TestStep14RawDecodePreservesBindingSemantics(t *testing.T) {
	var intent service.ModelRequestIntent
	err := testStep14Decode(json.RawMessage(`{"inputs":{"image":"bad"}}`), &intent, "模型报价请求格式错误")
	var typed *json.UnmarshalTypeError
	var appErr *kernel.AppError
	if !errors.As(err, &typed) || !errors.As(err, &appErr) || appErr.Status != 400 || err.Error() != "模型报价请求格式错误" {
		t.Fatalf("decode error chain changed: %v", err)
	}
	if err := testStep14Decode(json.RawMessage(`null`), &intent); err != nil {
		t.Fatal(err)
	}
	if err := testStep14Decode(json.RawMessage(`{"options":{"count":2,"ratio":0.5}}`), &intent); err != nil {
		t.Fatal(err)
	}
	if intent.Options["count"] != float64(2) || intent.Options["ratio"] != float64(0.5) {
		t.Fatalf("default numeric binding changed: %#v", intent.Options)
	}
	var request struct {
		Name string `json:"name" binding:"required"`
	}
	if err := testStep14Decode(json.RawMessage(`{}`), &request); err == nil {
		t.Fatal("binding validation skipped")
	}
}
