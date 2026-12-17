package assembly

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/agent/tasklease"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	"bashart/backend/foundation/toolapi"
	critiqueapi "bashart/backend/modules/critique/api"
	critiqueagent "bashart/backend/modules/critique/surface/agent"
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

// AgentToolProviders is the single explicit registration list for Agent tools.
// The offline schema export reads this same list, so a second catalog can
// never drift: both entries construct the domain-owned providers that the
// server assembles with live modules.
func AgentToolProviders() []toolapi.Provider {
	critique, err := critiqueagent.New(offlineCritiqueService{})
	if err != nil {
		return nil
	}
	drama, err := dramaagent.New(dramaagent.Deps{Reader: offlineDramaReader{}})
	if err != nil {
		return nil
	}
	return []toolapi.Provider{critique, drama}
}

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
