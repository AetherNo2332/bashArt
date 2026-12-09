package application

import (
	"yingce/backend/internal/model"
)

// WorkbenchStore limits persistence to the operations consumed by project orchestration.
type WorkbenchStore interface {
	ProjectUnitCanvasCounts(projectID string) (map[string]int64, error)
	ProjectOverviewMetrics(projectID string) (OverviewMetricRow, error)
	ProjectOverviewUnits(projectID string, limit int) ([]OverviewUnitRow, error)
	ProjectUnitShots(projectID string, unitID string) ([]model.Shot, error)
	ProjectUnitShotRevisions(projectID string, unitID string) ([]model.ShotRevision, error)
	ProjectUnitShotArtifacts(projectID string, unitID string) ([]model.ShotArtifact, error)
	ProjectUnitShotAssetReferences(projectID string, unitID string) ([]model.ShotAssetReference, error)
	ProjectAssetVersionsByIDs(projectID string, versionIDs []string) ([]model.AssetVersion, error)
	AssetRepresentationsByVersionIDs(versionIDs []string) ([]model.AssetRepresentation, error)
	ProjectUnitAssetCandidates(projectID string, unitID string) ([]model.ProjectAssetCandidate, error)
	ProjectUnitAssets(userID string, projectID string, unitID string) ([]model.Asset, error)
	ProjectWorkflowInstancesForUnit(projectID string, unitID string) ([]model.WorkflowInstance, error)
	ProjectCanvasSummariesPage(userID string, projectID string, page int, pageSize int) ([]model.CanvasProject, int64, error)
	ProjectCanvasUnitLinksForCanvases(projectID string, canvasIDs []string) ([]model.CanvasUnitLink, error)
	ProjectAssetCandidatesPage(projectID string, page int, pageSize int, unitID string, status string, category string, queryText string) ([]model.ProjectAssetCandidate, int64, error)
	ProjectAssetsPage(userID string, projectID string, page int, pageSize int, category string, mediaType string, status string, folderID *string, queryText string) ([]model.Asset, int64, error)
	ProjectAssetFacets(projectID string) ([]AssetCountRow, []AssetCountRow, error)
}
