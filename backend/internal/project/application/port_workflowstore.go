package application

import (
	"yingce/backend/internal/model"
)

// WorkflowStore limits persistence to the operations consumed by project orchestration.
type WorkflowStore interface {
	ProjectShots(projectID string) ([]model.Shot, error)
	ShotForProject(projectID string, shotID string) (*model.Shot, error)
	ShotRevisionForShot(shotID string, revisionID string) (*model.ShotRevision, error)
	ProjectShotRevisions(projectID string) ([]model.ShotRevision, error)
	ProjectShotArtifacts(projectID string) ([]model.ShotArtifact, error)
	ProjectShotAssetReferences(projectID string) ([]model.ShotAssetReference, error)
	ProjectAssetCandidates(projectID string) ([]model.ProjectAssetCandidate, error)
	ProjectAssetCandidate(projectID string, candidateID string) (*model.ProjectAssetCandidate, error)
	ConfirmProjectAssetCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink, createAsset bool) error
	WorkflowTemplateVersion(templateKey string, version int) (*model.WorkflowTemplateVersion, error)
	CreateWorkflowTemplateVersion(template *model.WorkflowTemplateVersion) error
	ProjectWorkflowInstances(projectID string) ([]model.WorkflowInstance, error)
	WorkflowInstanceForScope(projectID string, unitID string, templateVersionID string) (*model.WorkflowInstance, error)
	WorkflowInstance(id string) (*model.WorkflowInstance, error)
	WorkflowSteps(instanceID string) ([]model.WorkflowStepInstance, error)
	NextWorkflowStep(instanceID string, position int) (*model.WorkflowStepInstance, error)
	CreateWorkflowInstance(instance *model.WorkflowInstance, steps []model.WorkflowStepInstance) error
	WorkflowStepForProject(projectID string, stepID string) (*model.WorkflowStepInstance, error)
	UpdateWorkflowProgress(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string) error
	RegisterWorkflowTaskOutput(step *model.WorkflowStepInstance, next *model.WorkflowStepInstance, instance *model.WorkflowInstance, projectID string, link *model.WorkflowStepTask, representation *model.AssetRepresentation, productionLink *model.ProductionTaskLink, artifact *model.ShotArtifact) error
}
