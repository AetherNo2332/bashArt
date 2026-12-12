package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// The main composition publishes these typed bindings into its Service fields.
// No process-global registry or captured root-repository fallback is installed.
type step17CanvasBindings struct {
	Documents            *canvasapp.AgentDocumentApplication
	DocumentPort         canvasapp.AgentDocumentPort
	DocumentPortForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	CreateHoldingRun     func(*model.CloudAgentExecution, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, ...[]model.AgentConversationSkill) error
}

// Validation callbacks remain private to this composition host. Construction
// does not resolve models; each invocation uses its actual transaction store.
func newStep17CanvasHostForService(repo *repository.Repository, svc *Host) (*step17CanvasHost, error) {
	if repo == nil || svc == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return newStep17CanvasHost(repo, svc.ResourceStorageLocker(), func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
		if tx == nil || svc.ModelRuntimeForStore == nil {
			return nil, logicalmodel.ErrRuntimeUnavailable
		}
		return svc.ModelRuntimeForStore(tx)
	})
}

// May run before model construction: quota registration does not load models.
// Model-dependent calls resolve the transaction factory lazily and fail closed.
// Keep the configured notifier-bearing repository.
func newStep17CanvasBindings(repo *repository.Repository, svc *Host) (*step17CanvasBindings, error) {
	if repo == nil || svc == nil || repo != svc.HostRepository() {
		return nil, canvasapp.ErrUnavailable
	}
	host, err := newStep17CanvasHostForService(repo, svc)
	if err != nil {
		return nil, err
	}
	application, err := canvasapp.NewAgentDocumentApplication(host)
	if err != nil {
		return nil, err
	}
	bindings := &step17CanvasBindings{
		Documents: application, DocumentPort: host,
		CreateHoldingRun: runops.NewHoldingRunCreator(host.repo, host.storage),
		DocumentPortForStore: func(tx *repository.Repository) (canvasapp.AgentDocumentPort, error) {
			return newStep17CanvasHostForService(tx, svc)
		},
	}
	repo.SetStructuredWriteQuota(host.structuredWriteQuota)
	return bindings, nil
}
