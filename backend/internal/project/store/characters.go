package store

import (
	"yingce/backend/internal/model"
)

func (a Store) UpdateProject(project *model.Project) error {
	err := a.repo.UpdateProject(project)
	return Error(err)
}

func (a Store) DeleteProject(userID string, id string, canvasUpdates []model.CanvasProject) error {
	err := a.repo.DeleteProject(userID, id, canvasUpdates)
	return Error(err)
}

func (a Store) BumpProjectRevision(projectID string) error {
	err := a.repo.BumpProjectRevision(projectID)
	return Error(err)
}

func (a Store) ProjectUnits(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnits(projectID)
	return v0, Error(err)
}

func (a Store) ProjectUnitSummaries(projectID string) ([]model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnitSummaries(projectID)
	return v0, Error(err)
}

func (a Store) ProjectAssetCount(projectID string) (int64, error) {
	v0, err := a.repo.ProjectAssetCount(projectID)
	return v0, Error(err)
}

func (a Store) CreateProjectUnit(unit *model.ProjectUnit) error {
	err := a.repo.CreateProjectUnit(unit)
	return Error(err)
}

func (a Store) ImportProjectUnits(projectID string, units []model.ProjectUnit) error {
	err := a.repo.ImportProjectUnits(projectID, units)
	return Error(err)
}

func (a Store) ReorderProjectUnits(projectID string, unitIDs []string) error {
	err := a.repo.ReorderProjectUnits(projectID, unitIDs)
	return Error(err)
}

func (a Store) ProjectUnit(projectID string, id string) (*model.ProjectUnit, error) {
	v0, err := a.repo.ProjectUnit(projectID, id)
	return v0, Error(err)
}

func (a Store) UpdateProjectUnit(unit *model.ProjectUnit, invalidateWorkflow bool) error {
	err := a.repo.UpdateProjectUnit(unit, invalidateWorkflow)
	return Error(err)
}

func (a Store) DeleteProjectUnit(projectID string, id string) error {
	err := a.repo.DeleteProjectUnit(projectID, id)
	return Error(err)
}

func (a Store) CanvasUnitLink(projectID string, canvasID string, unitID string) (*model.CanvasUnitLink, error) {
	v0, err := a.repo.CanvasUnitLink(projectID, canvasID, unitID)
	return v0, Error(err)
}

func (a Store) UpsertCanvasUnitLink(link *model.CanvasUnitLink) error {
	err := a.repo.UpsertCanvasUnitLink(link)
	return Error(err)
}

func (a Store) ProjectCanvasSummaries(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasSummaries(userID, projectID)
	return v0, Error(err)
}

func (a Store) ProjectCanvasDocuments(userID string, projectID string) ([]model.CanvasProject, error) {
	v0, err := a.repo.ProjectCanvasDocuments(userID, projectID)
	return v0, Error(err)
}

func (a Store) ProjectCanvasUnitLinks(projectID string) ([]model.CanvasUnitLink, error) {
	v0, err := a.repo.ProjectCanvasUnitLinks(projectID)
	return v0, Error(err)
}

func (a Store) DeleteCanvasUnitLink(projectID string, canvasID string, unitID string) error {
	err := a.repo.DeleteCanvasUnitLink(projectID, canvasID, unitID)
	return Error(err)
}

func (a Store) ProjectAssets(userID string, projectID string) ([]model.Asset, error) {
	v0, err := a.repo.ProjectAssets(userID, projectID)
	return v0, Error(err)
}

func (a Store) ProjectAssetLink(projectID string, assetID string) (*model.ProjectAssetLink, error) {
	v0, err := a.repo.ProjectAssetLink(projectID, assetID)
	return v0, Error(err)
}

func (a Store) NextProjectAssetPosition(projectID string, folderID string) (int, error) {
	v0, err := a.repo.NextProjectAssetPosition(projectID, folderID)
	return v0, Error(err)
}

func (a Store) MoveProjectAsset(projectID string, assetID string, folderID string, position int) error {
	err := a.repo.MoveProjectAsset(projectID, assetID, folderID, position)
	return Error(err)
}

func (a Store) LinkProjectAsset(asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) (bool, error) {
	v0, err := a.repo.LinkProjectAsset(asset, version, link)
	return v0, Error(err)
}

func (a Store) DeleteProjectAssetLink(projectID string, assetID string) error {
	err := a.repo.DeleteProjectAssetLink(projectID, assetID)
	return Error(err)
}

func (a Store) ProjectAssetShotReferenceCount(projectID string, assetID string) (int64, error) {
	v0, err := a.repo.ProjectAssetShotReferenceCount(projectID, assetID)
	return v0, Error(err)
}

func (a Store) ProjectAssetLinked(projectID string, assetID string) (bool, error) {
	v0, err := a.repo.ProjectAssetLinked(projectID, assetID)
	return v0, Error(err)
}

func (a Store) UpdateAssetDomain(asset *model.Asset) error {
	err := a.repo.UpdateAssetDomain(asset)
	return Error(err)
}

func (a Store) AssetVersions(assetID string) ([]model.AssetVersion, error) {
	v0, err := a.repo.AssetVersions(assetID)
	return v0, Error(err)
}

func (a Store) ProjectAssetUsageRoles(projectID string, assetID string) ([]string, error) {
	v0, err := a.repo.ProjectAssetUsageRoles(projectID, assetID)
	return v0, Error(err)
}

func (a Store) AssetVersionForProject(projectID string, versionID string) (*model.AssetVersion, error) {
	v0, err := a.repo.AssetVersionForProject(projectID, versionID)
	return v0, Error(err)
}

func (a Store) CreateAssetVersion(version *model.AssetVersion) error {
	err := a.repo.CreateAssetVersion(version)
	return Error(err)
}

func (a Store) ProjectShots(projectID string) ([]model.Shot, error) {
	v0, err := a.repo.ProjectShots(projectID)
	return v0, Error(err)
}

func (a Store) ShotForProject(projectID string, shotID string) (*model.Shot, error) {
	v0, err := a.repo.ShotForProject(projectID, shotID)
	return v0, Error(err)
}

func (a Store) ShotRevisionForShot(shotID string, revisionID string) (*model.ShotRevision, error) {
	v0, err := a.repo.ShotRevisionForShot(shotID, revisionID)
	return v0, Error(err)
}

func (a Store) ProjectShotRevisions(projectID string) ([]model.ShotRevision, error) {
	v0, err := a.repo.ProjectShotRevisions(projectID)
	return v0, Error(err)
}

func (a Store) ProjectShotArtifacts(projectID string) ([]model.ShotArtifact, error) {
	v0, err := a.repo.ProjectShotArtifacts(projectID)
	return v0, Error(err)
}

func (a Store) ProjectShotAssetReferences(projectID string) ([]model.ShotAssetReference, error) {
	v0, err := a.repo.ProjectShotAssetReferences(projectID)
	return v0, Error(err)
}

func (a Store) ProjectAssetCandidates(projectID string) ([]model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidates(projectID)
	return v0, Error(err)
}

func (a Store) ProjectAssetCandidate(projectID string, candidateID string) (*model.ProjectAssetCandidate, error) {
	v0, err := a.repo.ProjectAssetCandidate(projectID, candidateID)
	return v0, Error(err)
}

func (a Store) ConfirmProjectAssetCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink, createAsset bool) error {
	err := a.repo.ConfirmProjectAssetCandidate(candidate, asset, version, link, createAsset)
	return Error(err)
}

func (a Store) WorkflowTemplateVersion(templateKey string, version int) (*model.WorkflowTemplateVersion, error) {
	v0, err := a.repo.WorkflowTemplateVersion(templateKey, version)
	return v0, Error(err)
}

func (a Store) CreateWorkflowTemplateVersion(template *model.WorkflowTemplateVersion) error {
	err := a.repo.CreateWorkflowTemplateVersion(template)
	return Error(err)
}

func (a Store) ProjectWorkflowInstances(projectID string) ([]model.WorkflowInstance, error) {
	v0, err := a.repo.ProjectWorkflowInstances(projectID)
	return v0, Error(err)
}

func (a Store) WorkflowInstanceForScope(projectID string, unitID string, templateVersionID string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstanceForScope(projectID, unitID, templateVersionID)
	return v0, Error(err)
}

func (a Store) WorkflowInstance(id string) (*model.WorkflowInstance, error) {
	v0, err := a.repo.WorkflowInstance(id)
	return v0, Error(err)
}

func (a Store) WorkflowSteps(instanceID string) ([]model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowSteps(instanceID)
	return v0, Error(err)
}

func (a Store) NextWorkflowStep(instanceID string, position int) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.NextWorkflowStep(instanceID, position)
	return v0, Error(err)
}

func (a Store) CreateWorkflowInstance(instance *model.WorkflowInstance, steps []model.WorkflowStepInstance) error {
	err := a.repo.CreateWorkflowInstance(instance, steps)
	return Error(err)
}

func (a Store) WorkflowStepForProject(projectID string, stepID string) (*model.WorkflowStepInstance, error) {
	v0, err := a.repo.WorkflowStepForProject(projectID, stepID)
	return v0, Error(err)
}

func (a Store) UpdateWorkflowProgress(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string) error {
	err := a.repo.UpdateWorkflowProgress(step, next, instance, projectID)
	return Error(err)
}

func (a Store) RegisterWorkflowTaskOutput(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string, link *model.WorkflowStepTask, representation *model.AssetRepresentation, productionLink *model.ProductionTaskLink, artifact *model.ShotArtifact) error {
	err := a.repo.RegisterWorkflowTaskOutput(step, next, instance, projectID, link, representation, productionLink, artifact)
	return Error(err)
}

func (a Store) ResourceForUser(userID string, id string) (*model.Resource, error) {
	v0, err := a.repo.ResourceForUser(userID, id)
	return v0, Error(err)
}

func (a Store) TaskForUser(userID string, id string) (*model.Task, error) {
	v0, err := a.repo.TaskForUser(userID, id)
	return v0, Error(err)
}
