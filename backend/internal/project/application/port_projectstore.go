package application

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

// ProjectStore limits persistence to the operations consumed by project orchestration.
type ProjectStore interface {
	CanvasDocumentJSON(project *model.CanvasProject) (json.RawMessage, error)
	Projects(userID string) ([]model.Project, error)
	ProjectsPage(userID string, page int, pageSize int) ([]model.Project, int64, error)
	ProjectForUser(userID string, id string) (*model.Project, error)
	CreateProject(project *model.Project) error
	UpdateProject(project *model.Project) error
	DeleteProject(userID string, id string, canvasUpdates []model.CanvasProject) error
	BumpProjectRevision(projectID string) error
	ProjectUnits(projectID string) ([]model.ProjectUnit, error)
	ProjectUnitSummaries(projectID string) ([]model.ProjectUnit, error)
	ProjectAssetCount(projectID string) (int64, error)
	CreateProjectUnit(unit *model.ProjectUnit) error
	ImportProjectUnits(projectID string, units []model.ProjectUnit) error
	ReorderProjectUnits(projectID string, unitIDs []string) error
	ProjectUnit(projectID string, id string) (*model.ProjectUnit, error)
	UpdateProjectUnit(unit *model.ProjectUnit, invalidateWorkflow bool) error
	DeleteProjectUnit(projectID string, id string) error
	CanvasUnitLink(projectID string, canvasID string, unitID string) (*model.CanvasUnitLink, error)
	UpsertCanvasUnitLink(link *model.CanvasUnitLink) error
	ProjectCanvasSummaries(userID string, projectID string) ([]model.CanvasProject, error)
	ProjectCanvasDocuments(userID string, projectID string) ([]model.CanvasProject, error)
	ProjectCanvasUnitLinks(projectID string) ([]model.CanvasUnitLink, error)
	DeleteCanvasUnitLink(projectID string, canvasID string, unitID string) error
	ProjectAssets(userID string, projectID string) ([]model.Asset, error)
	ProjectAssetLink(projectID string, assetID string) (*model.ProjectAssetLink, error)
	NextProjectAssetPosition(projectID string, folderID string) (int, error)
	MoveProjectAsset(projectID string, assetID string, folderID string, position int) error
	LinkProjectAsset(asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) (bool, error)
	DeleteProjectAssetLink(projectID string, assetID string) error
	ProjectAssetShotReferenceCount(projectID string, assetID string) (int64, error)
	ProjectAssetLinked(projectID string, assetID string) (bool, error)
	UpdateAssetDomain(asset *model.Asset) error
	AssetVersions(assetID string) ([]model.AssetVersion, error)
	ProjectAssetUsageRoles(projectID string, assetID string) ([]string, error)
	AssetVersionForProject(projectID string, versionID string) (*model.AssetVersion, error)
	CreateAssetVersion(version *model.AssetVersion) error
	ResourceForUser(userID string, id string) (*model.Resource, error)
	TaskForUser(userID string, id string) (*model.Task, error)
	ActiveTaskCountForProjectIDs(userID string, projectIDs []string) (int64, error)
	SuccessfulWorkflowTasksForProject(userID string, projectID string) ([]model.Task, error)
	ValidateCanvasDocument(canvas *model.CanvasProject) error
	CanvasProjectSnapshot(userID, canvasID string) (*model.CanvasProject, error)
}
