package assembly

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/agent/route"
	"bashart/backend/capability/agent/tasklease"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/modules/critique"
	critiqueapi "bashart/backend/modules/critique/api"
	critiqueagent "bashart/backend/modules/critique/surface/agent"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

// offlineCritiqueService and offlineDramaReader satisfy the provider
// constructors for the offline schema export only: the exported tool specs
// come from the same provider code, but no DB or service is opened at export
// time. Any actual Invoke on these stubs fails closed.
type offlineCritiqueService struct{}

func (offlineCritiqueService) GetReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	return critiqueapi.ReviewView{}, nil
}
func (offlineCritiqueService) StartReview(context.Context, critiqueapi.Caller, critiqueapi.StartReviewRequest) (critiqueapi.ReviewView, error) {
	return critiqueapi.ReviewView{}, nil
}
func (offlineCritiqueService) CancelReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	return critiqueapi.ReviewView{}, nil
}
func (offlineCritiqueService) RetryReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error) {
	return critiqueapi.ReviewView{}, nil
}
func (offlineCritiqueService) Rereview(context.Context, critiqueapi.Caller, string, string) (critiqueapi.ReviewView, error) {
	return critiqueapi.ReviewView{}, nil
}
func (offlineCritiqueService) ListReviews(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReviewJob, error) {
	return nil, nil
}
func (offlineCritiqueService) GetReport(context.Context, critiqueapi.Caller, string) (critiqueapi.ReportView, error) {
	return critiqueapi.ReportView{}, nil
}
func (offlineCritiqueService) ListReports(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReportView, error) {
	return nil, nil
}

type offlineDramaReader struct{}

func (offlineDramaReader) ListWorks(context.Context, dramaapi.Caller) ([]dramaapi.Work, error) {
	return nil, nil
}
func (offlineDramaReader) ListEpisodes(context.Context, dramaapi.Caller, string) ([]dramaapi.Episode, error) {
	return nil, nil
}
func (offlineDramaReader) EpisodeContext(context.Context, dramaapi.Caller, string, string) (dramaapi.EpisodeContext, error) {
	return dramaapi.EpisodeContext{}, nil
}

// critiqueToolService is the narrow Critique domain seam the domain-owned
// Agent tool and context providers depend on. *critique.Module satisfies it in
// production; the offline schema export supplies offlineCritiqueService. The
// module's provider constructors declare the same method set, so this alias is
// what lets the offline export and the live platform share one registration
// path without either importing the other's implementation.
type critiqueToolService interface {
	GetReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error)
	StartReview(context.Context, critiqueapi.Caller, critiqueapi.StartReviewRequest) (critiqueapi.ReviewView, error)
	CancelReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error)
	RetryReview(context.Context, critiqueapi.Caller, string) (critiqueapi.ReviewView, error)
	Rereview(context.Context, critiqueapi.Caller, string, string) (critiqueapi.ReviewView, error)
	ListReviews(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReviewJob, error)
	GetReport(context.Context, critiqueapi.Caller, string) (critiqueapi.ReportView, error)
	ListReports(context.Context, critiqueapi.Caller, critiqueapi.SourceRef) ([]critiqueapi.ReportView, error)
}

// newAgentToolProviders is the single tool registration path. Both the offline
// schema export (with fail-closed stubs) and the live Platform (with the
// assembled Critique and Drama modules) construct the exact same domain-owned
// providers through it. Offline stubs are arguments only to the offline
// caller; they never enter the runtime graph.
func newAgentToolProviders(critique critiqueToolService, drama dramaagent.Reader) ([]toolapi.Provider, error) {
	if critique == nil || drama == nil {
		return nil, fmt.Errorf("assembly: agent tool providers require Critique and Drama")
	}
	critiqueProvider, err := critiqueagent.New(critique)
	if err != nil {
		return nil, fmt.Errorf("critique agent tools: %w", err)
	}
	dramaProvider, err := dramaagent.New(dramaagent.Deps{Reader: drama})
	if err != nil {
		return nil, fmt.Errorf("drama agent tools: %w", err)
	}
	return []toolapi.Provider{critiqueProvider, dramaProvider}, nil
}

// newAgentContextProviders is the single context provider registration path
// over the same two domain seams. Context providers read the frozen turn and
// authorize every fetch through their own domain ports; they never write.
func newAgentContextProviders(critique critiqueToolService, drama dramaagent.Reader) ([]agentcontextapi.Provider, error) {
	if critique == nil || drama == nil {
		return nil, fmt.Errorf("assembly: agent context providers require Critique and Drama")
	}
	critiqueContext, err := critiqueagent.NewContextProvider(critique)
	if err != nil {
		return nil, fmt.Errorf("critique agent context: %w", err)
	}
	dramaContext, err := dramaagent.NewContextProvider(drama)
	if err != nil {
		return nil, fmt.Errorf("drama agent context: %w", err)
	}
	return []agentcontextapi.Provider{critiqueContext, dramaContext}, nil
}

// AgentToolProviders is the offline schema export entry. It renders the tool
// specs from the same provider constructors the runtime uses, with fail-closed
// stubs as the domain seams so no database, task or identity service is opened
// at export time. Any actual Invoke on these stubs fails closed. The runtime
// never calls this function: it builds its providers from live modules in
// wirePlatformAgentProviders.
func AgentToolProviders() []toolapi.Provider {
	providers, err := newAgentToolProviders(offlineCritiqueService{}, offlineDramaReader{})
	if err != nil {
		return nil
	}
	return providers
}

// ExportAgentToolSchema renders the offline tool-schema document from the
// same explicit AgentToolProviders registration. The command in cmd/ imports
// only assembly (never a capability implementation package).
func ExportAgentToolSchema() ([]byte, int, error) {
	catalog, err := route.New(route.Deps{Providers: AgentToolProviders()})
	if err != nil {
		return nil, 0, err
	}
	body, err := route.ExportSchema(catalog.Catalog())
	if err != nil {
		return nil, 0, err
	}
	return body, len(catalog.Catalog()), nil
}

// The live domain modules are the production implementations of the two seams
// the shared registration path consumes. This fails compilation if a module
// drops a provider-required method instead of discovering it at startup.
var (
	_ critiqueToolService = (*critique.Module)(nil)
	_ dramaagent.Reader   = (*drama.Module)(nil)
)

// The concrete Task module is the production implementation of the agent
// task-lease consumer port. This compile-time assertion is the only place the
// adapter names the implementation; no capability/agent code imports task.
var _ tasklease.Tasks = (*task.Module)(nil)

// AgentLeaseAuthorizer is the production tasklease subject/target gate backed
// by identity's public contracts: it mints the current background principal
// for userID, requires an active account and asks the single fail-closed
// TargetAuthorizer about the durable target binding. The userID and target are
// always the trusted values from the Task lease, never model-provided fields.
func AgentLeaseAuthorizer(subject *identity.Module) func(ctx context.Context, userID, targetKind, targetID string) error {
	if subject == nil {
		return nil
	}
	return func(ctx context.Context, userID, targetKind, targetID string) error {
		if strings.TrimSpace(userID) == "" || strings.TrimSpace(targetKind) == "" || strings.TrimSpace(targetID) == "" {
			return fmt.Errorf("agent lease subject/target is required")
		}
		principal, err := subject.TaskPrincipal(ctx, userID)
		if err != nil {
			return err
		}
		if principal.Status != "active" {
			return fmt.Errorf("agent lease subject is not active")
		}
		return subject.Authorize(ctx, principal, identityapi.AccessRequest{
			Kind: targetKind, Capability: identityapi.Capability("write"), Owners: []string{userID},
		})
	}
}

// NewAgentTaskLeases is the S4 assembly entry the controller can call to build
// the Agent task-lease adapter over the shared Task module and identity module.
// It fails closed when identity is missing (the gate would otherwise be nil).
func NewAgentTaskLeases(tasks *task.Module, subject *identity.Module) (*tasklease.T, error) {
	return tasklease.New(tasklease.Deps{Tasks: tasks, Authorize: AgentLeaseAuthorizer(subject)})
}
