package service

import (
	"yingce/backend/internal/access/modelaccess"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/app"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/assets/eagle"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/channeladmin"
	creationplatform "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	pluginapplication "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/policysettings/responseinterception"
	projectmod "yingce/backend/internal/project"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/storage"
	"yingce/backend/internal/storage/settingsapp"
	"yingce/backend/internal/systeminfo"
	"yingce/backend/internal/task"
	taskapplication "yingce/backend/internal/task/application"
	timelineapplication "yingce/backend/internal/timeline/application"
	workflowapplication "yingce/backend/internal/tools/workflow/application"
)

type AgentAvatarBundleManifest = appearance.AgentAvatarBundleManifest
type AgentAvatarBundleImport = appearance.AgentAvatarBundleImport

type (
	RuntimeStoragePolicy                   = platform.RuntimeStoragePolicy
	EcommerceAgentError                    = ecommerceagent.Error
	SaveEcommerceProjectRequest            = ecommercecatalog.SaveProjectRequest
	EcommerceCreativeDirectionsRequest     = ecommerceagent.DirectionsRequest
	EcommerceStyleChoice                   = ecommerceagent.EcommerceStyleChoice
	EcommerceAgentSetting                  = ecommerceagent.AgentSetting
	EcommerceOrchestrationSetting          = ecommerceagent.OrchestrationSetting
	EcommerceCreativeDirection             = ecommerceagent.Direction
	EcommerceCreativeDirectionsResponse    = ecommerceagent.DirectionsResponse
	EcommerceCreativeDirectionSelection    = ecommerceagent.DirectionSelection
	EcommerceKnowledgeEvidence             = ecommerceagent.KnowledgeEvidence
	DeleteEcommerceProjectsRequest         = ecommercecatalog.DeleteProjectsRequest
	EcommerceRoundImageUpdateRequest       = ecommercecatalog.RoundImageUpdateRequest
	BindProjectAssetImageRequest           = projectapplication.BindProjectAssetImageRequest
	PaymentOrderQuery                      = payment.PaymentOrderQuery
	PaymentReconciliationQuery             = payment.PaymentReconciliationQuery
	CloudAgentRequest                      = agentruntime.CloudAgentRequest
	CloudAgentRunViewOptions               = app.CloudAgentRunViewOptions
	CloudAgentMediaSettings                = app.CloudAgentMediaSettings
	CloudAgentUndoResult                   = runops.UndoResult
	CloudAgentCapabilitySet                = canvasruntime.CapabilitySet
	APICallLogPage                         = analytics.LogPage
	APICallLogQuery                        = analytics.LogQuery
	AccountFileStorageUsage                = storage.AccountFileStorageUsage
	AdminAppearanceSetting                 = appearance.AdminAppearanceSetting
	AdminStorageGrantRequest               = storage.AdminStorageGrantRequest
	AdminUserStorage                       = storage.AdminUserStorage
	AdminAuditPage                         = channeladmin.AdminAuditPage
	AdminCacheClearGroupResult             = systeminfo.AdminCacheClearGroupResult
	AdminCacheClearRequest                 = systeminfo.AdminCacheClearRequest
	AdminCacheClearResult                  = systeminfo.AdminCacheClearResult
	AdminChannelModelFetchResult           = channeladmin.AdminChannelModelFetchResult
	AdminChannelModelImportRequest         = channeladmin.AdminChannelModelImportRequest
	AdminChannelModelTestResult            = channeladmin.AdminChannelModelTestResult
	AdminChannelPage                       = channeladmin.ChannelPage
	AdminChannelReference                  = channeladmin.AdminChannelReference
	AdminCreditAdjustmentRequest           = billing.AdminCreditAdjustmentRequest
	AdminListQuery                         = channeladmin.AdminListQuery
	AdminLogicalModel                      = logicalmodel.AdminLogicalModel
	AdminLogicalRoute                      = logicalmodel.AdminLogicalRoute
	AdminPaymentOrderPage                  = payment.AdminPaymentOrderPage
	AdminPaymentProviderView               = payment.AdminPaymentProviderView
	AdminPaymentReconciliationItemPage     = payment.AdminPaymentReconciliationItemPage
	AdminPaymentReconciliationPage         = payment.AdminPaymentReconciliationPage
	AdminPluginStateView                   = pluginapplication.AdminPluginStateView
	AdminRedeemCodeDetail                  = billing.AdminRedeemCodeDetail
	AdminRedeemCodePage                    = billing.AdminRedeemCodePage
	AdminReferenceData                     = channeladmin.AdminReferenceData
	AdminResourceDeleteBlocked             = adminstorage.AdminResourceDeleteBlocked
	AdminResourceDeleteRequest             = adminstorage.AdminResourceDeleteRequest
	AdminResourceDeleteResult              = adminstorage.AdminResourceDeleteResult
	AdminResourcePage                      = adminstorage.AdminResourcePage
	AdminResourceQuery                     = adminstorage.AdminResourceQuery
	AdminResourceReferenceView             = adminstorage.AdminResourceReferenceView
	AdminStorageResourceView               = adminstorage.AdminStorageResourceView
	AdminStorageStats                      = adminstorage.AdminStorageStats
	AdminSystemPerformance                 = systeminfo.AdminSystemPerformance
	AdminTaskPage                          = channeladmin.AdminTaskPage
	AdminUser                              = channeladmin.AdminUser
	AdminUserDetail                        = channeladmin.AdminUserDetail
	AdminUserPage                          = channeladmin.AdminUserPage
	AdminUserReference                     = channeladmin.AdminUserReference
	AnalyticsFailureRow                    = analytics.FailureRow
	AnalyticsKPI                           = analytics.KPI
	AnalyticsModelRow                      = analytics.ModelRow
	AnalyticsOverview                      = analytics.Overview
	AnalyticsQuery                         = analytics.Query
	AnalyticsTrendPoint                    = analytics.TrendPoint
	AnalyticsUserRow                       = analytics.UserRow
	AnnouncementPage                       = announcement.AnnouncementPage
	AppError                               = kernel.AppError
	AppearanceSetting                      = appearance.AppearanceSetting
	AppearanceSkinButtonFill               = appearance.AppearanceSkinButtonFill
	AppearanceSkinButtons                  = appearance.AppearanceSkinButtons
	AppearanceSkinComponentTokens          = appearance.AppearanceSkinComponentTokens
	AppearanceSkinModeTokens               = appearance.AppearanceSkinModeTokens
	AppearanceSkinTheme                    = appearance.AppearanceSkinTheme
	AppearanceSkinTokens                   = appearance.AppearanceSkinTokens
	AdminArkGroupCreateRequest             = ark.AdminArkGroupCreateRequest
	AdminArkGroupQuery                     = ark.AdminArkGroupQuery
	AdminArkGroupUpdateRequest             = ark.AdminArkGroupUpdateRequest
	ArkAssetUploadInput                    = ark.ArkAssetUploadInput
	ArkGroupInput                          = ark.ArkGroupInput
	ArkPrivateAssetSettingRequest          = ark.SettingRequest
	ArkPrivateAssetSyncResult              = ark.SyncResult
	AssetCandidateInput                    = projectmod.AssetCandidateInput
	AuthError                              = kernel.AppError
	BillingOrderPage                       = billing.BillingOrderPage
	BindCharacterVoiceRequest              = projectapplication.BindCharacterVoiceRequest
	BulkDisableUsersRequest                = channeladmin.BulkDisableUsersRequest
	BulkDisableUsersResult                 = channeladmin.BulkDisableUsersResult
	CanvasStoryboardSplitRequest           = canvasapp.StoryboardSplitRequest
	CanvasStoryboardSplitResult            = canvasapp.StoryboardSplitResult
	CapabilityMatch                        = logicalmodel.CapabilityMatch
	CapabilitySpec                         = generation.CapabilitySpec
	ChannelModelCatalogDefaultParameters   = channeladmin.ChannelModelCatalogDefaultParameters
	ChannelModelCatalogItem                = channeladmin.ChannelModelCatalogItem
	ChannelModelCatalogOption              = channeladmin.ChannelModelCatalogOption
	ChannelModelCatalogOptions             = channeladmin.ChannelModelCatalogOptions
	ChannelModelPriceTierRequest           = channeladmin.ChannelModelPriceTierRequest
	ChannelModelRequest                    = channeladmin.ChannelModelRequest
	ChannelModelRepriceRequest             = channeladmin.ChannelModelRepriceRequest
	ChannelModelQuoteRequest               = logicalmodel.ChannelModelQuoteRequest
	ChannelModelSortRequest                = channeladmin.ChannelModelSortRequest
	ChannelModelTierRepriceRequest         = channeladmin.ChannelModelTierRepriceRequest
	ChannelModelsRequest                   = channeladmin.ChannelModelsRequest
	ChannelOrderItem                       = channeladmin.ChannelOrderItem
	ChannelOrderRequest                    = channeladmin.ChannelOrderRequest
	ChannelRequest                         = channeladmin.ChannelInput
	SystemChannelExport                    = channeladmin.SystemChannelExport
	SystemChannelImportResult              = channeladmin.SystemChannelImportResult
	ProviderCatalogVerifyRequest           = providercatalog.VerifyRequest
	ProviderCatalogInstallRequest          = providercatalog.InstallRequest
	CharacterAssetSummary                  = projectapplication.CharacterAssetSummary
	CharacterCardSummary                   = projectapplication.CharacterCardSummary
	CharacterRepresentationInput           = projectapplication.CharacterRepresentationInput
	CharacterRepresentationSummary         = projectapplication.CharacterRepresentationSummary
	CharacterVoiceSummary                  = projectapplication.CharacterVoiceSummary
	CompiledPrompt                         = prompts.CompiledPrompt
	ConfirmProjectAssetCandidateRequest    = projectapplication.ConfirmProjectAssetCandidateRequest
	CreateAdminUserRequest                 = channeladmin.CreateAdminUserRequest
	CreateAnnouncementRequest              = announcement.CreateAnnouncementRequest
	CreateBannerAnnouncementRequest        = announcement.CreateBannerAnnouncementRequest
	CreateAssetCandidatesRequest           = projectmod.CreateAssetCandidatesRequest
	CreateAssetFolderRequest               = assets.CreateAssetFolderRequest
	CreateAssetVersionRequest              = projectapplication.CreateAssetVersionRequest
	CreatePaymentOrderRequest              = payment.CreatePaymentOrderRequest
	CreateCharacterRequest                 = projectapplication.CreateCharacterRequest
	CreateProjectAssetFolderRequest        = projectapplication.CreateProjectAssetFolderRequest
	CreateProjectCharacterRequest          = projectapplication.CreateProjectCharacterRequest
	CreateProjectRequest                   = projectapplication.CreateProjectRequest
	CreateProjectShotRequest               = projectmod.CreateProjectShotRequest
	CreateProjectUnitRequest               = projectapplication.CreateProjectUnitRequest
	CreateRedeemBatchRequest               = billing.CreateRedeemBatchRequest
	CreateRedeemBatchResult                = billing.CreateRedeemBatchResult
	CreateTaskRequest                      = app.CreateTaskRequest
	CreationCanvasOp                       = creationplatform.CreationCanvasOp
	CreationDetail                         = creationplatform.CreationDetail
	CreationGuard                          = creationplatform.CreationGuard
	CreationQuote                          = creationplatform.CreationQuote
	CreationRequest                        = creationplatform.CreationRequest
	CreationRunOutput                      = creationplatform.CreationRunOutput
	CreationSubmissionOutput               = creationplatform.CreationSubmissionOutput
	CreditPolicy                           = billing.CreditPolicy
	BillingAutoRefundSetting               = billing.BillingAutoRefundSetting
	DiagnosticBundle                       = observability.DiagnosticBundle
	DiagnosticClientEvent                  = observability.DiagnosticClientEvent
	DiagnosticExportRequest                = observability.DiagnosticExportRequest
	DiagnosticPreview                      = observability.DiagnosticPreview
	DiagnosticRuntime                      = observability.DiagnosticRuntime
	DrawingEngineSetting                   = appearance.DrawingEngineSetting
	EagleAddItemRequest                    = eagle.AddItemRequest
	EagleCreatedItem                       = eagle.CreatedItem
	EagleFile                              = eagle.File
	EagleFolder                            = eagle.Folder
	EagleItem                              = eagle.Item
	EagleItemQuery                         = eagle.ItemQuery
	EagleLibrary                           = eagle.Library
	EmailCodeCooldownError                 = auth.EmailCodeCooldownError
	EmailSettingRequest                    = auth.EmailSettingRequest
	ErrorReason                            = kernel.ErrorReason
	FeatureAvailability                    = platform.FeatureAvailability
	ImageCapabilityConfig                  = generation.ImageCapabilityConfig
	ImageQualityConfig                     = generation.ImageQualityConfig
	ImageReferenceConfig                   = generation.ImageReferenceConfig
	ImageSizeConfig                        = generation.ImageSizeConfig
	ImageSizePreset                        = generation.ImageSizePreset
	ImportProjectUnitsRequest              = projectapplication.ImportProjectUnitsRequest
	InputConstraint                        = generation.InputConstraint
	LibTVImportRequest                     = auth.LibTVImportRequest
	LibTVSettingRequest                    = auth.LibTVSettingRequest
	LinkCanvasUnitRequest                  = projectapplication.LinkCanvasUnitRequest
	LinkProjectAssetRequest                = projectapplication.LinkProjectAssetRequest
	LinkShotAssetRequest                   = projectmod.LinkShotAssetRequest
	LinuxDOSettingRequest                  = auth.LinuxDOSettingRequest
	LogicalModelQuote                      = logicalmodel.LogicalModelQuote
	LogicalModelRequest                    = logicalmodel.LogicalModelRequest
	LogicalRouteRequest                    = logicalmodel.LogicalRouteRequest
	ModelCapabilityConfig                  = generation.ModelCapabilityConfig
	ModelCatalogResponse                   = providercatalog.ModelCatalogResponse
	ModelCatalogSource                     = providercatalog.ModelCatalogSource
	ModelError                             = kernel.ModelError
	ModelErrorCode                         = kernel.ModelErrorCode
	ModelPricingRequest                    = analytics.ModelPricingRequest
	ModelRequestIntent                     = logicalmodel.Intent
	MoveUserAssetsRequest                  = assets.MoveUserAssetsRequest
	OSSConnectionTestResult                = storage.OSSConnectionTestResult
	OSSSettingRequest                      = storage.SettingsRequest
	OptionConstraint                       = generation.OptionConstraint
	OutboundHeader                         = outbound.OutboundHeader
	ParameterSupport                       = generation.ParameterSupport
	PaymentCheckoutView                    = payment.PaymentCheckoutView
	PaymentOrderView                       = payment.PaymentOrderView
	PaymentProviderView                    = payment.PaymentProviderView
	PluginManagementView                   = plugincenter.PluginManagementView
	PluginManifestView                     = plugincenter.PluginManifestView
	PluginProviderCatalogItem              = plugincenter.ProviderCatalogItem
	PluginStateView                        = pluginapplication.PluginStateView
	PluginView                             = plugincenter.PluginView
	ProjectAssetCandidatePage              = projectapplication.ProjectAssetCandidatePage
	ProjectAssetFilter                     = projectapplication.ProjectAssetFilter
	ProjectAssetPage                       = projectapplication.ProjectAssetPage
	ProjectAssetSummary                    = projectapplication.ProjectAssetSummary
	ProjectCanvasPage                      = projectapplication.ProjectCanvasPage
	ProjectCharacterDetail                 = projectapplication.ProjectCharacterDetail
	ProjectCore                            = projectapplication.ProjectCore
	ProjectDetail                          = projectapplication.ProjectDetail
	ProjectListPage                        = projectapplication.ProjectListPage
	ProjectOverview                        = projectapplication.ProjectOverview
	ProjectOverviewMetrics                 = projectapplication.ProjectOverviewMetrics
	ProjectOverviewUnit                    = projectapplication.ProjectOverviewUnit
	ProjectShotAssetReference              = projectapplication.ProjectShotAssetReference
	ProjectShotAssetReferenceVersion       = projectapplication.ProjectShotAssetReferenceVersion
	ProjectSummary                         = projectapplication.ProjectSummary
	ProjectUnitSummaries                   = projectapplication.ProjectUnitSummaries
	ProjectUnitWorkspace                   = projectapplication.ProjectUnitWorkspace
	ProjectWorkflowDetail                  = projectapplication.ProjectWorkflowDetail
	PromptOperationDefinition              = prompts.PromptOperationDefinition
	PromptTemplateRequest                  = prompts.PromptTemplateRequest
	PromptTemplateVariable                 = prompts.PromptTemplateVariable
	ProviderTaskQueryResult                = taskapplication.ProviderTaskQueryResult
	PublicAppearanceSetting                = appearance.PublicAppearanceSetting
	PublicArkPrivateAssetSetting           = ark.PublicSetting
	PublicChannelCatalog                   = providercatalog.PublicChannelCatalog
	PublicChannelModel                     = providercatalog.PublicChannelModel
	PublicChannelModelPrice                = channeladmin.PublicChannelPrice
	PublicChannelModelPriceTier            = providercatalog.PublicChannelModelPriceTier
	PublicCreditPolicy                     = billing.PublicCreditPolicy
	PublicDrawingEngineSetting             = appearance.PublicDrawingEngineSetting
	PublicFeatureAvailability              = platform.PublicFeatureAvailability
	PublicLogicalModel                     = logicalmodel.PublicLogicalModel
	PublicLogicalModelPriceTier            = logicalmodel.PublicLogicalModelPriceTier
	PublicModelAvailability                = providercatalog.PublicModelAvailability
	PublicModelAvailabilityDataState       = providercatalog.PublicModelAvailabilityDataState
	PublicModelAvailabilityDay             = providercatalog.PublicModelAvailabilityDay
	PublicModelChannel                     = channeladmin.PublicChannel
	PublicOSSSetting                       = settingsapp.PublicOSSSetting
	PublicRuntimeLimits                    = platform.PublicRuntimeLimits
	PublicRuntimePolicySetting             = platform.PublicRuntimePolicySetting
	RedeemBatchPage                        = billing.RedeemBatchPage
	RegisterTaskOutputRequest              = projectapplication.RegisterTaskOutputRequest
	RegistrationSettingRequest             = auth.RegistrationSettingRequest
	ReorderProjectUnitsRequest             = projectapplication.ReorderProjectUnitsRequest
	ReplaceCharacterRepresentationsRequest = projectapplication.ReplaceCharacterRepresentationsRequest
	ReplaceProjectUnitShotInput            = projectmod.ReplaceProjectUnitShotInput
	ReplaceProjectUnitShotsRequest         = projectmod.ReplaceProjectUnitShotsRequest
	ResolveBillingBatchFailure             = billing.ResolveBillingBatchFailure
	ResolveBillingBatchRequest             = billing.ResolveBillingBatchRequest
	ResolveBillingBatchResult              = billing.ResolveBillingBatchResult
	ResolveBillingRequest                  = billing.ResolveBillingRequest
	ResourceDelivery                       = assets.ResourceDelivery
	ResourceAccessResult                   = resource.ResourceAccessResult
	ResourceAccessOptions                  = assets.AccessOptions
	ResourceAccessRequest                  = assets.AccessRequest
	ResourceAccess                         = assets.ResourceAccess
	ResourceStream                         = assets.ResourceStream
	ResponseInterceptionRule               = responseinterception.Rule
	ResponseInterceptionSetting            = responseinterception.Setting
	RouteSimulationCandidate               = logicalmodel.RouteSimulationCandidate
	RouteSimulationResult                  = logicalmodel.RouteSimulationResult
	RoutedModel                            = logicalmodel.RoutedModel
	RunPaymentReconciliationRequest        = payment.RunPaymentReconciliationRequest
	RunningHubWorkflowFetchRequest         = workflowapplication.RunningHubWorkflowFetchRequest
	RuntimePolicySetting                   = platform.RuntimePolicySetting
	RuntimeRequestPolicy                   = platform.RuntimeRequestPolicy
	RuntimeResourcePolicy                  = platform.RuntimeResourcePolicy
	RuntimeTaskPolicy                      = platform.RuntimeTaskPolicy
	Service                                = app.Service
	ShotRevisionInput                      = projectmod.ShotRevisionInput
	StorageMigrationSummary                = storage.StorageMigrationSummary
	StyleProfileFavoriteRequest            = prompts.StyleProfileFavoriteRequest
	StyleProfileRequest                    = prompts.StyleProfileRequest
	SystemPerformanceCacheGroup            = systeminfo.SystemPerformanceCacheGroup
	SystemPerformanceDisk                  = systeminfo.SystemPerformanceDisk
	SystemPerformanceHost                  = systeminfo.SystemPerformanceHost
	SystemPerformanceMemory                = systeminfo.SystemPerformanceMemory
	SystemPerformanceRedis                 = systeminfo.SystemPerformanceRedis
	SystemPerformanceRedisPool             = systeminfo.SystemPerformanceRedisPool
	TapNowImportRequest                    = auth.TapNowImportRequest
	TaskBillingSummary                     = task.BillingSummary
	TaskClientContext                      = task.ClientContext
	TaskListOptions                        = taskapplication.TaskListOptions
	TaskSummary                            = task.Summary
	TextCapabilityConfig                   = generation.TextCapabilityConfig
	TextReferenceConfig                    = generation.TextReferenceConfig
	TextReplayResult                       = taskapplication.TextReplayResult
	TimelineRenderCreateRequest            = timelineapplication.TimelineRenderCreateRequest
	TimelineTranscriptionCreateRequest     = timelineapplication.TimelineTranscriptionCreateRequest
	RevokeStorageGrantRequest              = storage.RevokeStorageGrantRequest
	TopupProductRequest                    = payment.TopupProductRequest
	UpdateAnnouncementRequest              = announcement.UpdateAnnouncementRequest
	UpdateBannerAnnouncementRequest        = announcement.UpdateBannerAnnouncementRequest
	UpdateAssetFolderRequest               = assets.UpdateAssetFolderRequest
	UpdateManager                          = updateadmin.UpdateManager
	UpdatePaymentProviderConfigRequest     = payment.UpdatePaymentProviderConfigRequest
	UpdateProjectAssetFolderRequest        = projectapplication.UpdateProjectAssetFolderRequest
	UpdateProjectAssetRequest              = projectapplication.UpdateProjectAssetRequest
	UpdateProjectCharacterRequest          = projectapplication.UpdateProjectCharacterRequest
	UpdateProjectRequest                   = projectapplication.UpdateProjectRequest
	UpdateProjectUnitRequest               = projectapplication.UpdateProjectUnitRequest
	UpdateUserRequest                      = channeladmin.UpdateUserRequest
	UserGroupRequest                       = modelaccess.UserGroupRequest
	UserGroupView                          = modelaccess.UserGroupView
	PublicUserGroup                        = modelaccess.PublicUserGroup
	PaymentSettings                        = payment.PaymentSettings
	UpdateWorkflowStepRequest              = projectapplication.UpdateWorkflowStepRequest
	UserAnnouncementFeed                   = announcement.UserAnnouncementFeed
	UserAssetPage                          = assets.UserAssetPage
	UserAssetPageFilter                    = assets.UserAssetPageFilter
	UserPromptCustomizationRequest         = prompts.UserPromptCustomizationRequest
	UserPromptPreference                   = prompts.UserPromptPreference
	VideoBooleanConfig                     = generation.VideoBooleanConfig
	VideoCapabilityConfig                  = generation.VideoCapabilityConfig
	VideoDurationConfig                    = generation.VideoDurationConfig
	VideoReferenceConfig                   = generation.VideoReferenceConfig
	VoiceProfileSummary                    = projectapplication.VoiceProfileSummary
	WalletSummary                          = billing.WalletSummary
	WorkflowField                          = generation.WorkflowField
)

var CloudAgentCapabilitySetInfo = canvasruntime.CapabilitySetInfo
var CloudAgentSupportedToolNames = app.CloudAgentSupportedToolNames
