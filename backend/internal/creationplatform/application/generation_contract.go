package application

import (
	"encoding/json"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

// GenerationCommitter owns task persistence and its existing cross-domain hooks.
// Task, order and submission must commit atomically before audit or wake.
type GenerationCommitter interface {
	CommitCreationPlatformTask(*model.Task, *model.BillingOrder, *model.PlatformSubmission, *model.DramaJob) error
}

type GenerationStore interface {
	PlatformPriceSignature(*model.Task, string, string) (string, error)
	TaskForUser(string, string) (*model.Task, error)
	PlatformSubmissionForTask(string, string) (*model.PlatformSubmission, error)
}

type ModelCatalogPort interface {
	CreationModelCatalog(string, Capability) (ModelCatalog, error)
}

type ResolvedSubmission struct {
	UserID   string
	Business BusinessRef
	Key      string
	Request  TaskRequest
	DramaJob *model.DramaJob
	// Prepare retains caller-private admission hooks without serializing them.
	// Nil uses the injected TaskPreparer. It is never decoded from HTTP input.
	Prepare     func() (PreparedTask, error)
	Commit      func(*model.Task, *model.BillingOrder, *model.PlatformSubmission, *model.DramaJob) error
	Fingerprint string
}

type GenerationOptions struct {
	Store      GenerationStore
	Prepare    TaskPreparer
	Commit     GenerationCommitter
	Catalog    ModelCatalogPort
	References *ReferenceService
	Secrets    SecretProtector
	Core       *ContractService
	Workbench  WorkbenchPort
}

type WorkbenchPort interface {
	RequireOwnedEcommerceProject(string, string) error
	RequireTaskGenerationFeaturesRaw(string, string, string, string, string, json.RawMessage) error
	ResolveWorkbenchTask(string, workbench.TaskInput) (*workbench.TaskResolution, error)
	WorkbenchTasks(string, string, bool, int) ([]taskmod.Summary, error)
}

type RawReferences interface {
	HydrateTaskMediaReferencesRaw(string, json.RawMessage) (json.RawMessage, error)
}
