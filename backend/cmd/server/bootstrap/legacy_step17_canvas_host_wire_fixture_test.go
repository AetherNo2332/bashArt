package bootstrap

import (
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// The main composition publishes these typed bindings into its Service fields.
// No process-global registry or captured root-repository fallback is installed.
type legacyFixtureStep17CanvasBindings struct {
	Documents            *canvasapp.AgentDocumentApplication
	DocumentPort         canvasapp.AgentDocumentPort
	DocumentPortForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	CreateHoldingRun     func(*model.CloudAgentExecution, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, ...[]model.AgentConversationSkill) error
}

// Validation callbacks remain private to this composition host. Construction
// does not resolve models; each invocation uses its actual transaction store.
func legacyFixtureNewStep17CanvasHostForService(repo *repository.Repository, svc *Host) (*legacyFixtureStep17CanvasHost, error) {
	if repo == nil || svc == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return legacyFixtureNewStep17CanvasHost(repo, svc.ResourceStorageLocker(), func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
		if tx == nil || svc.ModelRuntimeForStore == nil {
			return nil, logicalmodel.ErrRuntimeUnavailable
		}
		return svc.ModelRuntimeForStore(tx)
	})
}

// May run before model construction: quota registration does not load models.
// Model-dependent calls resolve the transaction factory lazily and fail closed.
// Keep the configured notifier-bearing repository.
func legacyFixtureNewStep17CanvasBindings(repo *repository.Repository, svc *Host) (*legacyFixtureStep17CanvasBindings, error) {
	if repo == nil || svc == nil || repo != svc.HostRepository() {
		return nil, canvasapp.ErrUnavailable
	}
	host, err := legacyFixtureNewStep17CanvasHostForService(repo, svc)
	if err != nil {
		return nil, err
	}
	application, err := canvasapp.NewAgentDocumentApplication(host)
	if err != nil {
		return nil, err
	}
	bindings := &legacyFixtureStep17CanvasBindings{
		Documents: application, DocumentPort: host,
		CreateHoldingRun: host.createHoldingRun,
		DocumentPortForStore: func(tx *repository.Repository) (canvasapp.AgentDocumentPort, error) {
			return legacyFixtureNewStep17CanvasHostForService(tx, svc)
		},
	}
	repo.SetStructuredWriteQuota(host.structuredWriteQuota)
	return bindings, nil
}
