package bootstrap

import (
	"yingce/backend/internal/model"
)

func (a projectTestStore) UpdateProject(project *model.Project) error {
	err := a.repo.UpdateProject(project)
	return projectTestStoreError(err)
}

func (a projectTestStore) DeleteProject(userID string, id string, canvasUpdates []model.CanvasProject) error {
	err := a.repo.DeleteProject(userID, id, canvasUpdates)
	return projectTestStoreError(err)
}

func (a projectTestStore) BumpProjectRevision(projectID string) error {
	err := a.repo.BumpProjectRevision(projectID)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectUnits(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnits(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectUnitSummaries(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnitSummaries(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetCount(projectID string) (int64, error) {
	v0, err := a.repo.ProjectAssetCount(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) CreateProjectUnit(unit *model.ProjectUnit) error {
	err := a.repo.CreateProjectUnit(unit)
	return projectTestStoreError(err)
}

func (a projectTestStore) ImportProjectUnits(projectID string, units []model.ProjectUnit) error {
	err := a.repo.ImportProjectUnits(projectID, units)
	return projectTestStoreError(err)
}

func (a projectTestStore) ReorderProjectUnits(projectID string, unitIDs []string) error {
	err := a.repo.ReorderProjectUnits(projectID, unitIDs)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnit(projectID, id)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) UpdateProjectUnit(unit *model.ProjectUnit, invalidateWorkflow bool) error {
	err := a.repo.UpdateProjectUnit(unit, invalidateWorkflow)
	return projectTestStoreError(err)
}

func (a projectTestStore) DeleteProjectUnit(projectID string, id string) error {
	err := a.repo.DeleteProjectUnit(projectID, id)
	return projectTestStoreError(err)
}

func (a projectTestStore) CanvasUnitLink(projectID string, canvasID string, unitID string) (*model.CanvasUnitLink, error) {
	v0, err := a.repo.CanvasUnitLink(projectID, canvasID, unitID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) UpsertCanvasUnitLink(link *model.CanvasUnitLink) error {
	err := a.repo.UpsertCanvasUnitLink(link)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectCanvasSummaries(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasSummaries(userID, projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectCanvasDocuments(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasDocuments(userID, projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectCanvasUnitLinks(projectID string) ([]model.CanvasUnitLink, error) {
	v0, err := a.repo.ProjectCanvasUnitLinks(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) DeleteCanvasUnitLink(projectID string, canvasID string, unitID string) error {
	err := a.repo.DeleteCanvasUnitLink(projectID, canvasID, unitID)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssets(userID string, projectID string) ([]model.Asset, error) {
	v0, err := a.repo.ProjectAssets(userID, projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetLink(projectID string, assetID string) (*model.ProjectAssetLink, error) {
	v0, err := a.repo.ProjectAssetLink(projectID, assetID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) NextProjectAssetPosition(projectID string, folderID string) (int, error) {
	v0, err := a.repo.NextProjectAssetPosition(projectID, folderID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) MoveProjectAsset(projectID string, assetID string, folderID string, position int) error {
	err := a.repo.MoveProjectAsset(projectID, assetID, folderID, position)
	return projectTestStoreError(err)
}

func (a projectTestStore) LinkProjectAsset(asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) (bool, error) {
	v0, err := a.repo.LinkProjectAsset(asset, version, link)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) DeleteProjectAssetLink(projectID string, assetID string) error {
	err := a.repo.DeleteProjectAssetLink(projectID, assetID)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetShotReferenceCount(projectID string, assetID string) (int64, error) {
	v0, err := a.repo.ProjectAssetShotReferenceCount(projectID, assetID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetLinked(projectID string, assetID string) (bool, error) {
	v0, err := a.repo.ProjectAssetLinked(projectID, assetID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) UpdateAssetDomain(asset *model.Asset) error {
	err := a.repo.UpdateAssetDomain(asset)
	return projectTestStoreError(err)
}

func (a projectTestStore) AssetVersions(assetID string) ([]model.AssetVersion, error) {
	v0, err := a.repo.AssetVersions(assetID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetUsageRoles(projectID string, assetID string) ([]string, error) {
	v0, err := a.repo.ProjectAssetUsageRoles(projectID, assetID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) AssetVersionForProject(projectID string, versionID string) (*model.AssetVersion, error) {
	v0, err := a.repo.AssetVersionForProject(projectID, versionID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) CreateAssetVersion(version *model.AssetVersion) error {
	err := a.repo.CreateAssetVersion(version)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectShots(projectID string) ([]model.Shot, error) {
	v0, err := a.repo.ProjectShots(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ShotForProject(projectID string, shotID string) (*model.Shot, error) {
	v0, err := a.repo.ShotForProject(projectID, shotID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ShotRevisionForShot(shotID string, revisionID string) (*model.ShotRevision, error) {
	v0, err := a.repo.ShotRevisionForShot(shotID, revisionID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectShotRevisions(projectID string) ([]model.ShotRevision, error) {
	v0, err := a.repo.ProjectShotRevisions(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectShotArtifacts(projectID string) ([]model.ShotArtifact, error) {
	v0, err := a.repo.ProjectShotArtifacts(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectShotAssetReferences(projectID string) ([]model.ShotAssetReference, error) {
	v0, err := a.repo.ProjectShotAssetReferences(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetCandidates(projectID string) ([]model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidates(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ProjectAssetCandidate(projectID string, candidateID string) (*model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidate(projectID, candidateID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) ConfirmProjectAssetCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink, createAsset bool) error {
	err := a.repo.ConfirmProjectAssetCandidate(candidate, asset, version, link, createAsset)
	return projectTestStoreError(err)
}

func (a projectTestStore) WorkflowTemplateVersion(templateKey string, version int) (*model.WorkflowTemplateVersion, error) {
	v0, err := a.repo.WorkflowTemplateVersion(templateKey, version)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) CreateWorkflowTemplateVersion(template *model.WorkflowTemplateVersion) error {
	err := a.repo.CreateWorkflowTemplateVersion(template)
	return projectTestStoreError(err)
}

func (a projectTestStore) ProjectWorkflowInstances(projectID string) ([]model.WorkflowInstance, error) {
	v0, err := a.repo.ProjectWorkflowInstances(projectID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) WorkflowInstanceForScope(projectID string, unitID string, templateVersionID string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstanceForScope(projectID, unitID, templateVersionID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) WorkflowInstance(id string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstance(id)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) WorkflowSteps(instanceID string) ([]model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowSteps(instanceID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) NextWorkflowStep(instanceID string, position int) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.NextWorkflowStep(instanceID, position)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) CreateWorkflowInstance(instance *model.WorkflowInstance, steps []model.WorkflowStepInstance) error {
	err := a.repo.CreateWorkflowInstance(instance, steps)
	return projectTestStoreError(err)
}

func (a projectTestStore) WorkflowStepForProject(projectID string, stepID string) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowStepForProject(projectID, stepID)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) UpdateWorkflowProgress(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string) error {
	err := a.repo.UpdateWorkflowProgress(step, next, instance, projectID)
	return projectTestStoreError(err)
}

func (a projectTestStore) RegisterWorkflowTaskOutput(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string, link *model.WorkflowStepTask, representation *model.AssetRepresentation, productionLink *model.ProductionTaskLink, artifact *model.ShotArtifact) error {
	err := a.repo.RegisterWorkflowTaskOutput(step, next, instance, projectID, link, representation, productionLink, artifact)
	return projectTestStoreError(err)
}

func (a projectTestStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	v0, err := a.repo.ResourceForUser(userID, id)
	return v0, projectTestStoreError(err)
}

func (a projectTestStore) TaskForUser(userID string, id string) (*model.Task, error) {
	v0, err := a.repo.TaskForUser(userID, id)
	return v0, projectTestStoreError(err)
}
