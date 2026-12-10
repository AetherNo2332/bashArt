package bootstrap

import (
	"yingce/backend/internal/model"
)

func (a step15ProjectStore) UpdateProject(project *model.Project) error {
	err := a.repo.UpdateProject(project)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) DeleteProject(userID string, id string, canvasUpdates []model.CanvasProject) error {
	err := a.repo.DeleteProject(userID, id, canvasUpdates)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) BumpProjectRevision(projectID string) error {
	err := a.repo.BumpProjectRevision(projectID)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnits(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnits(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnitSummaries(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnitSummaries(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetCount(projectID string) (int64, error) {
	v0, err := a.repo.ProjectAssetCount(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateProjectUnit(unit *model.ProjectUnit) error {
	err := a.repo.CreateProjectUnit(unit)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ImportProjectUnits(projectID string, units []model.ProjectUnit) error {
	err := a.repo.ImportProjectUnits(projectID, units)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ReorderProjectUnits(projectID string, unitIDs []string) error {
	err := a.repo.ReorderProjectUnits(projectID, unitIDs)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnit(projectID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UpdateProjectUnit(unit *model.ProjectUnit, invalidateWorkflow bool) error {
	err := a.repo.UpdateProjectUnit(unit, invalidateWorkflow)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) DeleteProjectUnit(projectID string, id string) error {
	err := a.repo.DeleteProjectUnit(projectID, id)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) CanvasUnitLink(projectID string, canvasID string, unitID string) (*model.CanvasUnitLink, error) {
	v0, err := a.repo.CanvasUnitLink(projectID, canvasID, unitID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UpsertCanvasUnitLink(link *model.CanvasUnitLink) error {
	err := a.repo.UpsertCanvasUnitLink(link)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCanvasSummaries(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasSummaries(userID, projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCanvasDocuments(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasDocuments(userID, projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectCanvasUnitLinks(projectID string) ([]model.CanvasUnitLink, error) {
	v0, err := a.repo.ProjectCanvasUnitLinks(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) DeleteCanvasUnitLink(projectID string, canvasID string, unitID string) error {
	err := a.repo.DeleteCanvasUnitLink(projectID, canvasID, unitID)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssets(userID string, projectID string) ([]model.Asset, error) {
	v0, err := a.repo.ProjectAssets(userID, projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetLink(projectID string, assetID string) (*model.ProjectAssetLink, error) {
	v0, err := a.repo.ProjectAssetLink(projectID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) NextProjectAssetPosition(projectID string, folderID string) (int, error) {
	v0, err := a.repo.NextProjectAssetPosition(projectID, folderID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) MoveProjectAsset(projectID string, assetID string, folderID string, position int) error {
	err := a.repo.MoveProjectAsset(projectID, assetID, folderID, position)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) LinkProjectAsset(asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) (bool, error) {
	v0, err := a.repo.LinkProjectAsset(asset, version, link)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) DeleteProjectAssetLink(projectID string, assetID string) error {
	err := a.repo.DeleteProjectAssetLink(projectID, assetID)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetShotReferenceCount(projectID string, assetID string) (int64, error) {
	v0, err := a.repo.ProjectAssetShotReferenceCount(projectID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetLinked(projectID string, assetID string) (bool, error) {
	v0, err := a.repo.ProjectAssetLinked(projectID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UpdateAssetDomain(asset *model.Asset) error {
	err := a.repo.UpdateAssetDomain(asset)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetVersions(assetID string) ([]model.AssetVersion, error) {
	v0, err := a.repo.AssetVersions(assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetUsageRoles(projectID string, assetID string) ([]string, error) {
	v0, err := a.repo.ProjectAssetUsageRoles(projectID, assetID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) AssetVersionForProject(projectID string, versionID string) (*model.AssetVersion, error) {
	v0, err := a.repo.AssetVersionForProject(projectID, versionID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateAssetVersion(version *model.AssetVersion) error {
	err := a.repo.CreateAssetVersion(version)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectShots(projectID string) ([]model.Shot, error) {
	v0, err := a.repo.ProjectShots(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ShotForProject(projectID string, shotID string) (*model.Shot, error) {
	v0, err := a.repo.ShotForProject(projectID, shotID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ShotRevisionForShot(shotID string, revisionID string) (*model.ShotRevision, error) {
	v0, err := a.repo.ShotRevisionForShot(shotID, revisionID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectShotRevisions(projectID string) ([]model.ShotRevision, error) {
	v0, err := a.repo.ProjectShotRevisions(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectShotArtifacts(projectID string) ([]model.ShotArtifact, error) {
	v0, err := a.repo.ProjectShotArtifacts(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectShotAssetReferences(projectID string) ([]model.ShotAssetReference, error) {
	v0, err := a.repo.ProjectShotAssetReferences(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetCandidates(projectID string) ([]model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidates(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectAssetCandidate(projectID string, candidateID string) (*model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidate(projectID, candidateID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) ConfirmProjectAssetCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink, createAsset bool) error {
	err := a.repo.ConfirmProjectAssetCandidate(candidate, asset, version, link, createAsset)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) WorkflowTemplateVersion(templateKey string, version int) (*model.WorkflowTemplateVersion, error) {
	v0, err := a.repo.WorkflowTemplateVersion(templateKey, version)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateWorkflowTemplateVersion(template *model.WorkflowTemplateVersion) error {
	err := a.repo.CreateWorkflowTemplateVersion(template)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ProjectWorkflowInstances(projectID string) ([]model.WorkflowInstance, error) {
	v0, err := a.repo.ProjectWorkflowInstances(projectID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) WorkflowInstanceForScope(projectID string, unitID string, templateVersionID string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstanceForScope(projectID, unitID, templateVersionID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) WorkflowInstance(id string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstance(id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) WorkflowSteps(instanceID string) ([]model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowSteps(instanceID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) NextWorkflowStep(instanceID string, position int) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.NextWorkflowStep(instanceID, position)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) CreateWorkflowInstance(instance *model.WorkflowInstance, steps []model.WorkflowStepInstance) error {
	err := a.repo.CreateWorkflowInstance(instance, steps)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) WorkflowStepForProject(projectID string, stepID string) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowStepForProject(projectID, stepID)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) UpdateWorkflowProgress(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string) error {
	err := a.repo.UpdateWorkflowProgress(step, next, instance, projectID)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) RegisterWorkflowTaskOutput(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string, link *model.WorkflowStepTask, representation *model.AssetRepresentation, productionLink *model.ProductionTaskLink, artifact *model.ShotArtifact) error {
	err := a.repo.RegisterWorkflowTaskOutput(step, next, instance, projectID, link, representation, productionLink, artifact)
	return step15ProjectStoreError(err)
}

func (a step15ProjectStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	v0, err := a.repo.ResourceForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}

func (a step15ProjectStore) TaskForUser(userID string, id string) (*model.Task, error) {
	v0, err := a.repo.TaskForUser(userID, id)
	return v0, step15ProjectStoreError(err)
}
