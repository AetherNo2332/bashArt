package handler

import (
	"context"
	"encoding/json"
	"mime/multipart"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type AppearanceSettingHTTPPort interface {
	CurrentUserReader
	Appearance() (*service.PublicAppearanceSetting, error)
	AdminAppearance(*model.User) (*service.AdminAppearanceSetting, error)
	UpdateAppearance(*model.User, service.AppearanceSetting) (*service.AdminAppearanceSetting, error)
	ResetAppearance(*model.User) (*service.AdminAppearanceSetting, error)
	UploadAppearanceAsset(*model.User, string, *multipart.FileHeader) (*model.Resource, error)
	PrepareAppearanceAssetDelivery(string, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
	PrepareUpdateAnnouncementDelivery(*model.User, string, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}
type AvatarBundleHTTPPort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	UploadAgentAvatarBundleRaw(*model.User, *multipart.FileHeader) (json.RawMessage, error)
	AgentAvatarBundleAsset(*model.User, string, string) ([]byte, string, error)
}
type Live2DHTTPPort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	UploadLive2DRaw(*model.User, *multipart.FileHeader) (json.RawMessage, error)
	Live2DAsset(*model.User, string, string) ([]byte, string, error)
}
type AppearancePorts struct {
	Settings AppearanceSettingHTTPPort
	Avatar   AvatarBundleHTTPPort
	Live2D   Live2DHTTPPort
}
type CreationHTTPPort interface {
	CurrentUserReader
	ListCreationRunsRaw(string) (json.RawMessage, error)
	GetCreationRunRaw(string, string) (json.RawMessage, error)
	CreationCanvasSnapshotRaw(string, string) (json.RawMessage, error)
	CreateCreationRunRaw(string, json.RawMessage) (json.RawMessage, error)
	PrepareCreationSubmissionRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ApproveCreationSubmissionsRaw(string, string, json.RawMessage) (json.RawMessage, error)
	RefreshCreationSubmissionRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ExecuteCreationSubmissionRaw(string, string, json.RawMessage) (json.RawMessage, error)
	CreateRunCanvasRaw(string, string, json.RawMessage) (json.RawMessage, error)
	CommitCreationCanvasRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ChangeCreationRunRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
}
type LibTVHTTPPort interface {
	CurrentUserReader
	AdminLibTVSetting(*model.User) (*auth.PublicLibTVSetting, error)
	UpdateLibTVSetting(*model.User, service.LibTVSettingRequest) (*auth.PublicLibTVSetting, error)
	TestLibTV(*model.User, string) error
	ImportLibTVRaw(string, string, string) (json.RawMessage, error)
}
type TapNowHTTPPort interface {
	CurrentUserReader
	ImportTapNowRaw(string, string, string) (json.RawMessage, error)
}
type RunningHubHTTPPort interface {
	CurrentUserReader
	RequireWorkflowPluginForUser(string, string) error
	FetchRunningHubWorkflowInfoRaw(context.Context, service.RunningHubWorkflowFetchRequest) (json.RawMessage, error)
	FetchRunningHubAppInfoRaw(context.Context, service.RunningHubWorkflowFetchRequest) (json.RawMessage, error)
}
type ProjectUnitHTTPPort interface {
	CurrentUserReader
	CreateProjectUnitRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ProjectUnitSummariesRaw(string, string) (json.RawMessage, error)
	GetProjectUnitRaw(string, string, string) (json.RawMessage, error)
	ProjectUnitWorkspaceRaw(string, string, string) (json.RawMessage, error)
	ImportProjectUnitsRaw(string, string, json.RawMessage) ([]model.ProjectUnit, error)
	ReorderProjectUnitsRaw(string, string, json.RawMessage) ([]string, error)
	UpdateProjectUnitRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	DeleteProjectUnit(string, string, string) error
	LinkCanvasUnitRaw(string, string, json.RawMessage) (json.RawMessage, error)
	UnlinkCanvasUnit(string, string, string, string) error
	UnlinkCanvasProject(string, string, string) error
	ProjectCanvasesPageRaw(string, string, int, int) (json.RawMessage, error)
}
type ProjectWorkflowHTTPPort interface {
	CurrentUserReader
	CreateUnitWorkflowRaw(string, string, string) (json.RawMessage, error)
	UpdateWorkflowStepRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	RegisterTaskOutputRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	CreateProjectShotRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ReplaceProjectUnitShotsRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	CreateShotRevisionRaw(string, string, string, json.RawMessage) (json.RawMessage, json.RawMessage, error)
	DeleteProjectShot(string, string, string) error
	LinkShotAssetRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	UnlinkShotAsset(string, string, string, string) error
	CreateProjectAssetCandidatesRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ProjectAssetCandidatesPageRaw(string, string, int, int, string, string, string, string) (json.RawMessage, error)
	ConfirmProjectAssetCandidateRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
}
type UserResourceHTTPPorts struct {
	Access   ResourceAccessBatchPort
	Settings UserOSSSettingsPort
	Read     UserResourceReadPort
	Import   UserResourceImportPort
	Delivery UserResourceDeliveryPort
	Files    ResourceFilePort
}
type Step15Ports struct {
	Appearance      AppearancePorts
	Creation        CreationHTTPPort
	Drama           DramaHTTPPorts
	ProjectUnits    ProjectUnitHTTPPort
	ProjectWorkflow ProjectWorkflowHTTPPort
	LibTV           LibTVHTTPPort
	TapNow          TapNowHTTPPort
	RunningHub      RunningHubHTTPPort
	UserResources   UserResourceHTTPPorts
	Response        ResponseInterceptionPort
}

type DramaProjectHTTPPort interface {
	dramaAuth
	ListDramasRaw(userID string, req service.DramaListRequest) (json.RawMessage, error)
	DramaAssetSchemesRaw() (json.RawMessage, error)
	DramaModelCatalogRaw(userID string) (json.RawMessage, error)
	EstimateDramaRaw(userID string, req json.RawMessage) (json.RawMessage, error)
	CreateDramaRaw(userID string, req json.RawMessage) (json.RawMessage, error)
	DramaDraftRaw(userID string, projectID string) (json.RawMessage, error)
	SaveDramaDraftRaw(userID string, projectID string, req json.RawMessage) (json.RawMessage, error)
	DeleteDrama(userID string, projectID string) error
	DramaSummaryRaw(userID string, projectID string) (json.RawMessage, error)
	UpdateDramaSettingsRaw(userID string, projectID string, req json.RawMessage) (json.RawMessage, error)
}
type DramaLifecycleHTTPPort interface {
	dramaAuth
	SetDramaRunningRaw(userID string, projectID string, running bool) (json.RawMessage, error)
	RetryFailedDramaRaw(userID, projectID string) (json.RawMessage, error)
	DramaJobsRaw(userID string, projectID string, limit int) (json.RawMessage, error)
	ReleaseDramaMediaRaw(userID string, projectID string, req json.RawMessage) (json.RawMessage, error)
	DramaJobDetailRaw(userID string, projectID string, jobID string) (json.RawMessage, error)
	RegenerateDramaCastsRaw(userID, projectID string, req json.RawMessage) (json.RawMessage, error)
}
type DramaChapterHTTPPort interface {
	dramaAuth
	DramaChapterOutlineRaw(userID, projectID string) (json.RawMessage, error)
	ProduceDramaChaptersRaw(userID, projectID string, req json.RawMessage) (json.RawMessage, error)
	DramaChapterRaw(userID string, projectID string, chapterID string) (json.RawMessage, error)
	UpdateDramaChapterRaw(userID, projectID, chapterID string, req json.RawMessage) (json.RawMessage, error)
}
type DramaEpisodeHTTPPort interface {
	dramaAuth
	AddDramaEpisodeRaw(userID, projectID string, req json.RawMessage) (json.RawMessage, error)
	DramaEpisodeDetailRaw(userID string, projectID string, episodeID string) (json.RawMessage, error)
	DeleteDramaEpisode(userID, projectID, episodeID, confirm string) error
	UpdateDramaEpisodeRaw(userID, projectID, episodeID string, req json.RawMessage) (json.RawMessage, error)
	ApproveDramaEpisodeRaw(userID, projectID, episodeID string) (json.RawMessage, error)
	RescriptDramaEpisodeRaw(userID string, projectID string, episodeID string) (json.RawMessage, error)
}
type DramaSegmentHTTPPort interface {
	dramaAuth
	GenerateDramaSegmentsRaw(userID, projectID, episodeID string, req json.RawMessage) (json.RawMessage, error)
	RequestDramaSegmentPromptsRaw(userID string, projectID string, episodeID string, req json.RawMessage) (json.RawMessage, error)
	ReprocessDramaSegmentVideoRaw(userID, projectID, episodeID string, index int) (json.RawMessage, error)
	UpdateDramaSegmentRaw(userID string, projectID string, episodeID string, index int, req json.RawMessage) error
	AdoptDramaSegmentVideoRaw(userID, projectID, episodeID string, index int, req json.RawMessage) (json.RawMessage, error)
}
type DramaCanvasHTTPPort interface {
	dramaAuth
	DramaCanvasRaw(userID, projectID string) (json.RawMessage, error)
	DramaCanvasAssetsRaw(userID, projectID string, req json.RawMessage) (json.RawMessage, error)
	DramaTakesRaw(userID, projectID, ownerID, kind string) (json.RawMessage, error)
	UpdateDramaShotRaw(userID, projectID, shotID string, req json.RawMessage) (json.RawMessage, error)
	InsertDramaShotRaw(userID, projectID, shotID string, req json.RawMessage) (json.RawMessage, error)
}
type DramaExportHTTPPort interface {
	dramaAuth
	dramaArchiveWriter
	PrepareDramaJianyingDraft(userID, projectID, episodeID string, req service.DramaJianyingDraftRequest) (*service.DramaArchive, error)
	PrepareDramaAssetPackage(userID, projectID string, req service.DramaAssetPackageRequest) (*service.DramaArchive, error)
}
type DramaCastHTTPPort interface {
	dramaAuth
	DeleteDramaShot(userID, projectID, shotID string) error
	DramaCastsRaw(userID string, projectID string) (json.RawMessage, error)
	UpdateDramaCastRaw(userID string, projectID string, castID string, req json.RawMessage) (json.RawMessage, error)
	SetDramaCastImageRaw(userID, projectID, castID string, req json.RawMessage) (json.RawMessage, error)
	AddDramaCastLookRaw(userID, projectID, castID string, req json.RawMessage) (json.RawMessage, error)
	UpdateDramaCastLookRaw(userID, projectID, lookID string, req json.RawMessage) (json.RawMessage, error)
	DeleteDramaCastLookRaw(userID, projectID, lookID string, restyleSegments bool) (json.RawMessage, error)
}
type DramaVoiceHTTPPort interface {
	dramaAuth
	SetDramaCastVoiceRaw(userID, projectID, castID string, req json.RawMessage, clear bool) (json.RawMessage, error)
	DramaCastImpactRaw(userID string, projectID string, castID string) (json.RawMessage, error)
	RegenerateDramaCastRaw(userID string, projectID string, castID string, restyleSegments bool) (json.RawMessage, error)
}

type DramaHTTPPorts struct {
	Project   DramaProjectHTTPPort
	Lifecycle DramaLifecycleHTTPPort
	Chapter   DramaChapterHTTPPort
	Episode   DramaEpisodeHTTPPort
	Segment   DramaSegmentHTTPPort
	Canvas    DramaCanvasHTTPPort
	Export    DramaExportHTTPPort
	Cast      DramaCastHTTPPort
	Voice     DramaVoiceHTTPPort
}
