package bootstrap

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
)

func (a step15ProjectStore) CanvasDocumentJSON(project *model.CanvasProject) (json.RawMessage, error) {
	v0, err := a.repo.CanvasDocumentJSON(project)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetImageReferences(userID string, assetIDs []string) ([]projectapp.AssetImageReference, error) {
	v0, err := a.repo.ProjectAssetImageReferences(userID, assetIDs)
	var x0 []projectapp.AssetImageReference
	if v0 != nil {
		x0 = make([]projectapp.AssetImageReference, len(v0))
		for j, row := range v0 {
			x0[j] = projectapp.AssetImageReference{AssetID: row.AssetID, ResourceID: row.ResourceID}
		}
	}
	return x0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CommitProjectAssetImage(projectID string, expectedVersionID string, asset *model.Asset, version *model.AssetVersion, representation *model.AssetRepresentation) (bool, error) {
	v0, err := a.repo.CommitProjectAssetImage(projectID, expectedVersionID, asset, version, representation)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCharacterAsset(userID string, projectID string, assetID string) (*model.Asset, error) {
	v0, err := a.repo.ProjectCharacterAsset(userID, projectID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UserCharacterAsset(userID string, assetID string) (*model.Asset, error) {
	v0, err := a.repo.UserCharacterAsset(userID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UserCharacterAssetsPage(userID string, query string, page int, pageSize int) ([]model.Asset, int64, error) {
	v0, v1, err := a.repo.UserCharacterAssetsPage(userID, query, page, pageSize)
	return v0, v1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UserCharacterAssetsByIDs(userID string, ids []string) ([]model.Asset, error) {
	v0, err := a.repo.UserCharacterAssetsByIDs(userID, ids)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetVersion(id string) (*model.AssetVersion, error) {
	v0, err := a.repo.AssetVersion(id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetRepresentations(assetVersionID string) ([]model.AssetRepresentation, error) {
	v0, err := a.repo.AssetRepresentations(assetVersionID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetRepresentationsForTask(taskID string) ([]model.AssetRepresentation, error) {
	v0, err := a.repo.AssetRepresentationsForTask(taskID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UnboundCharacterTurnaroundTasks(userID string, projectID string) ([]model.Task, error) {
	v0, err := a.repo.UnboundCharacterTurnaroundTasks(userID, projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CharacterVoiceBinding(assetVersionID string) (*model.CharacterVoiceBinding, error) {
	v0, err := a.repo.CharacterVoiceBinding(assetVersionID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) VoiceProfileForUser(userID string, id string) (*model.VoiceProfile, error) {
	v0, err := a.repo.VoiceProfileForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) VoiceProfiles(userID string) ([]model.VoiceProfile, error) {
	v0, err := a.repo.VoiceProfiles(userID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) EnsureVoiceProfiles(profiles []model.VoiceProfile) error {
	err := a.repo.EnsureVoiceProfiles(profiles)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateVoiceProfile(profile *model.VoiceProfile) error {
	err := a.repo.CreateVoiceProfile(profile)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) RenameVoiceProfile(userID, id, name string) error {
	err := a.repo.RenameVoiceProfile(userID, id, name)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) VoiceProfileBySampleResource(userID string, resourceID string) (*model.VoiceProfile, error) {
	v0, err := a.repo.VoiceProfileBySampleResource(userID, resourceID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateUserCharacter(asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error {
	err := a.repo.CreateUserCharacter(asset, version, representations, voice)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateProjectCharacter(projectID string, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) error {
	err := a.repo.CreateProjectCharacter(projectID, asset, version, link)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) SaveCharacterVersion(projectID string, asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error {
	err := a.repo.SaveCharacterVersion(projectID, asset, version, representations, voice)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ConfirmProjectCharacterCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error {
	err := a.repo.ConfirmProjectCharacterCandidate(candidate, asset, version, representations, voice)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitCanvasCounts(projectID string) (map[string]int64, error) {
	v0, err := a.repo.ProjectUnitCanvasCounts(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectOverviewMetrics(projectID string) (projectapp.OverviewMetricRow, error) {
	v0, err := a.repo.ProjectOverviewMetrics(projectID)
	x0 := projectapp.OverviewMetricRow{UnitCount: v0.UnitCount, CompletedUnitCount: v0.CompletedUnitCount, TotalWordCount: v0.TotalWordCount, UnitsWithoutText: v0.UnitsWithoutText, UnitsWithoutShots: v0.UnitsWithoutShots, CanvasCount: v0.CanvasCount, AssetCount: v0.AssetCount, ShotCount: v0.ShotCount, PendingCandidateCount: v0.PendingCandidateCount, ReadyStoryboardCount: v0.ReadyStoryboardCount, ReadyPrevizCount: v0.ReadyPrevizCount, ReadyVideoCount: v0.ReadyVideoCount, TimelineRenderSucceededCount: v0.TimelineRenderSucceededCount, StaleArtifactCount: v0.StaleArtifactCount}
	return x0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectOverviewUnits(projectID string, limit int) ([]projectapp.OverviewUnitRow, error) {
	v0, err := a.repo.ProjectOverviewUnits(projectID, limit)
	var x0 []projectapp.OverviewUnitRow
	if v0 != nil {
		x0 = make([]projectapp.OverviewUnitRow, len(v0))
		for j, row := range v0 {
			x0[j] = projectapp.OverviewUnitRow{ProjectUnit: row.ProjectUnit, ShotCount: row.ShotCount, CandidateCount: row.CandidateCount, CanvasCount: row.CanvasCount}
		}
	}
	return x0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitShots(projectID string, unitID string) ([]model.Shot, error) {
	v0, err := a.repo.ProjectUnitShots(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitShotRevisions(projectID string, unitID string) ([]model.ShotRevision, error) {
	v0, err := a.repo.ProjectUnitShotRevisions(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitShotArtifacts(projectID string, unitID string) ([]model.ShotArtifact, error) {
	v0, err := a.repo.ProjectUnitShotArtifacts(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitShotAssetReferences(projectID string, unitID string) ([]model.ShotAssetReference, error) {
	v0, err := a.repo.ProjectUnitShotAssetReferences(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetVersionsByIDs(projectID string, versionIDs []string) ([]model.AssetVersion, error) {
	v0, err := a.repo.ProjectAssetVersionsByIDs(projectID, versionIDs)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetRepresentationsByVersionIDs(versionIDs []string) ([]model.AssetRepresentation, error) {
	v0, err := a.repo.AssetRepresentationsByVersionIDs(versionIDs)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitAssetCandidates(projectID string, unitID string) ([]model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectUnitAssetCandidates(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitAssets(userID string, projectID string, unitID string) ([]model.Asset, error) {
	v0, err := a.repo.ProjectUnitAssets(userID, projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectWorkflowInstancesForUnit(projectID string, unitID string) ([]model.WorkflowInstance, error) {
	v0, err := a.repo.ProjectWorkflowInstancesForUnit(projectID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCanvasSummariesPage(userID string, projectID string, page int, pageSize int) ([]model.CanvasProject, int64, error) {
	v0, v1, err := a.repo.ProjectCanvasSummariesPage(userID, projectID, page, pageSize)
	return v0, v1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCanvasUnitLinksForCanvases(projectID string, canvasIDs []string) ([]model.CanvasUnitLink, error) {
	v0, err := a.repo.ProjectCanvasUnitLinksForCanvases(projectID, canvasIDs)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetCandidatesPage(projectID string, page int, pageSize int, unitID string, status string, category string, queryText string) ([]model.ProjectAssetCandidate, int64, error) {
	v0, v1, err := a.repo.ProjectAssetCandidatesPage(projectID, page, pageSize, unitID, status, category, queryText)
	return v0, v1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetsPage(userID string, projectID string, page int, pageSize int, category string, mediaType string, status string, folderID *string, queryText string) ([]model.Asset, int64, error) {
	v0, v1, err := a.repo.ProjectAssetsPage(userID, projectID, page, pageSize, category, mediaType, status, folderID, queryText)
	return v0, v1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetFacets(projectID string) ([]projectapp.AssetCountRow, []projectapp.AssetCountRow, error) {
	v0, v1, err := a.repo.ProjectAssetFacets(projectID)
	var x0 []projectapp.AssetCountRow
	if v0 != nil {
		x0 = make([]projectapp.AssetCountRow, len(v0))
		for j, row := range v0 {
			x0[j] = projectapp.AssetCountRow{Key: row.Key, Count: row.Count}
		}
	}
	var x1 []projectapp.AssetCountRow
	if v1 != nil {
		x1 = make([]projectapp.AssetCountRow, len(v1))
		for j, row := range v1 {
			x1[j] = projectapp.AssetCountRow{Key: row.Key, Count: row.Count}
		}
	}
	return x0, x1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetForUser(userID string, id string) (*model.Asset, error) {
	v0, err := a.repo.AssetForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UpsertAsset(asset *model.Asset) error {
	err := a.repo.UpsertAsset(asset)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) CanvasProjectForUser(userID string, id string) (*model.CanvasProject, error) {
	v0, err := a.repo.CanvasProjectForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssignCanvasToProject(userID string, canvasID string, projectID string) error {
	err := a.repo.AssignCanvasToProject(userID, canvasID, projectID)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) UnassignCanvasFromProject(userID string, projectID string, canvasID string, updatedAt time.Time, revision int64) error {
	err := a.repo.UnassignCanvasFromProject(userID, projectID, canvasID, updatedAt, revision)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) Projects(userID string) ([]model.Project, error) {
	v0, err := a.repo.Projects(userID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectsPage(userID string, page int, pageSize int) ([]model.Project, int64, error) {
	v0, v1, err := a.repo.ProjectsPage(userID, page, pageSize)
	return v0, v1, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectForUser(userID string, id string) (*model.Project, error) {
	v0, err := a.repo.ProjectForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateProject(project *model.Project) error {
	err := a.repo.CreateProject(project)
	return step15ProjectStoreError(err)
}
