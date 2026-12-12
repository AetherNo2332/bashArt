package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterCanvasAPI 注册当前公开 HTTP API。main 把它挂在 /api。前后端一起发布，不做路径版本前缀。
func RegisterCanvasAPI(api *gin.RouterGroup, ports CanvasAPIPorts) {
	identity := ports.Auth.Auth
	// 必须先于所有业务路由挂载；Gin 只把中间件应用到之后注册的路由。
	api.Use(StorageReadOnlyGuard(ports.Resources.Guard))
	RegisterOpenAPIRoutes(api)
	registerChannelOrderRoutes(api, ports.Admin.ChannelOrder)
	RegisterAuthRoutes(api, ports.Auth, ports.Notifications)
	RegisterAppearanceRoutes(api, ports.Final.Appearance, ports.Platform.Runtime)
	RegisterFeatureAvailabilityRoutes(api, identity, ports.Platform.Features)
	RegisterRuntimePolicyRoutes(api, identity, ports.Platform.Policy)
	RegisterAgentRoutes(api, ports.Agent.Identity, ports.Platform.Runtime, ports.Agent)
	RegisterAgentCLIRoutes(api, identity, ports.CanvasCLI)
	RegisterAgentWorkspaceRoutes(api, ports.Agent.Identity, ports.Agent.Workspace)
	RegisterAgentMemoryRoutes(api, ports.Agent.Identity, ports.Agent.Memory, ports.Agent.Preferences)
	RegisterResponseInterceptionRoutes(api, ports.Final.Response)
	RegisterAdminRoutes(api,
		func(r *gin.RouterGroup) { registerAdminUserRoutes(r, ports.Admin.Users) },
		func(r *gin.RouterGroup) { registerAdminUserGroupRoutes(r, ports.Admin.UserGroups) },
		func(r *gin.RouterGroup) { registerAdminChannelRoutes(r, ports.Admin.Channels) },
		func(r *gin.RouterGroup) { registerAdminSettingRoutes(r, ports.Admin.Settings) },
		func(r *gin.RouterGroup) { registerAdminAPILogRoutes(r, ports.Admin.APILogs) },
		func(r *gin.RouterGroup) { registerAdminLoginLogRoutes(r, ports.Admin.LoginLogs) },
		func(r *gin.RouterGroup) { registerEmailRoutes(r, ports.Admin.Email) })
	RegisterAgentSchedulerAdminRoutes(api, ports.Agent.Identity, ports.Agent.Scheduler, ports.Agent.ToolCount)
	RegisterAgentWebSearchAdminRoutes(api, ports.Agent.Identity, ports.Agent.WebSearch)
	RegisterAdminPromptRoutes(api, identity, ports.Prompts.Admin)
	RegisterStyleProfileRoutes(api, identity, ports.Prompts.Style)
	RegisterAgentMemoryAdminRoutes(api, ports.Agent.Identity, ports.Agent.Memory)
	RegisterAdminAnalyticsRoutes(api, ports.Admin.Analytics)
	RegisterAdminAgentSkillDefaultsRoutes(api, ports.Admin.AgentSkills)
	RegisterAdminAgentWorkerRoutes(api, ports.Admin.AgentWorkers)
	RegisterAdminStorageRoutes(api, ports.Admin.Storage)
	RegisterAdminUpdateRoutes(api, ports.Admin.Updates)
	RegisterAdminSystemPerformanceRoutes(api, ports.Admin.Performance)
	RegisterAnnouncementRoutes(api, ports.Announcement, ports.Platform.Runtime)
	RegisterFinanceRoutes(api, ports.Finance)
	RegisterCreationRoutes(api, ports.Final.Creation)
	RegisterPaymentRoutes(api, ports.Payment)
	RegisterReferralRoutes(api, ports.Referral)
	RegisterLibTVRoutes(api, ports.Final.LibTV)
	RegisterTapNowRoutes(api, ports.Final.TapNow)
	RegisterChannelModelRoutes(api, ports.Admin.ChannelModels, ports.Platform.Features)
	RegisterLogicalModelRoutes(api, ports.Admin.LogicalModels)
	RegisterModelCatalogRoutes(api, ports.Admin.ModelCatalog)
	RegisterSystemProxyRoutes(api, ports.SystemProxy, ports.Platform.SystemProxy)
	RegisterCustomRelayRoutes(api, ports.CustomRelay, ports.Platform.CustomRelay)
	RegisterTaskRoutes(api, ports.TaskWrite, ports.Platform.Runtime, ports.TaskRead)
	RegisterCreationPlatformRoutes(api, identity, ports.Platform.Creation, ports.Platform.Runtime)
	RegisterWorkbenchRoutes(api, identity, ports.Workbench)
	RegisterEcommerceRoutes(api, ports.Ecommerce, ports.Platform.Runtime)
	RegisterEcommerceAgentRoutes(api, ports.Ecommerce)
	RegisterRunningHubRoutes(api, ports.Final.RunningHub)
	RegisterSkillRoutes(api, identity, ports.Skills, ports.SkillCuration)
	RegisterAdminSkillRoutes(api, identity, ports.AdminSkills)
	RegisterToolRoutes(api, identity, ports.Tools)
	RegisterPoseLibraryRoutes(api, identity, ports.PoseLibrary, ports.Platform.Runtime)
	RegisterInspirationFeedRoutes(api, identity, ports.InspirationFeed)
	RegisterUserDataRoutes(api, identity, ports.Final.UserResources, ports.UserData, ports.Platform.Runtime)
	RegisterCanvasShotMigrationRoutes(api, identity, ports.CanvasShots, ports.Platform.Runtime)
	RegisterCanvasRealtimeRoutes(api, identity, ports.CanvasRealtime)
	RegisterCanvasHistoryRoutes(api, identity, ports.CanvasHistory, ports.Platform.Runtime)
	registerCanvasEventsRoute(api, identity, ports.CanvasEvents)
	RegisterUserSubmapPresetRoutes(api, identity, ports.UserSubmapPresets)
	RegisterChunkedUploadRoutes(api, ports.Resources.Uploads, ports.Platform.Runtime)
	RegisterDiagnosticsRoutes(api, ports.Auth.Auth, ports.Diagnostics)
	RegisterPluginRoutes(api, ports.Plugins, ports.Platform.Features)
	RegisterLibraryRoutes(api, ports.Library)
	RegisterFeedbackRoutes(api, ports.Feedback)
	RegisterStorageGrantRoutes(api, ports.Resources.Grants)
	RegisterArkPortraitRoutes(api, ports.Ark, ports.Platform.Runtime)
	projectAPI := api.Group("")
	projectAPI.Use(RequireFeature(identity, ports.Platform.Features, service.FeatureShortDrama))
	projects := ports.Projects
	projects.Units = func(r *gin.RouterGroup) { registerProjectUnitRoutes(r, ports.Final.ProjectUnits) }
	projects.Workflows = func(r *gin.RouterGroup) { registerProjectWorkflowRoutes(r, ports.Final.ProjectWorkflow) }
	projects.Drama = func(r *gin.RouterGroup) { registerDramaRoutes(r, ports.Final.Drama) }
	RegisterProjectRoutes(projectAPI, projects)
	// 独立短剧工作台有自己的开放开关：关掉 drama 不影响 /shortplays，反之亦然。
	shortplayAPI := api.Group("")
	shortplayAPI.Use(RequireFeature(identity, ports.Platform.Features, service.FeatureShortplay))
	registerShortplayRoutes(shortplayAPI, ports.Auth.Auth, ports.Shortplay)
	RegisterCanvasShareRoutes(api, identity, ports.CanvasShares)
}

func RegisterOpenAPIRoutes(api *gin.RouterGroup) {
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
	})
}
