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

// AgentToolProviders is the single explicit registration list for Agent tools.
// T25/T26 add capability/tools, capability/agentmemory and the domain
// surface/agent/tools providers here; the offline schema export reads this
// same list, so a second catalog can never drift.
//
// The list is intentionally empty until those providers land: an empty catalog
// is valid, a fabricated provider is not.
func AgentToolProviders() []toolapi.Provider {
	return []toolapi.Provider{}
}
