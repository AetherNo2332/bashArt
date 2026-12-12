package materializer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskcontract "yingce/backend/internal/task"
)

// ErrLeaseAuthority means the execution lease does not match the durable task,
// control binding, or canvas binding. It is a hard failure: no canvas write may
// start from an unverified lease.
var ErrLeaseAuthority = errors.New("canvas materialization: execution lease authority is invalid")

type materializationLeaseKey struct{}

func withMaterializationLease(ctx context.Context, lease taskcontract.ExecutionLease) context.Context {
	return context.WithValue(ctx, materializationLeaseKey{}, lease)
}

func materializationLeaseFrom(ctx context.Context) *taskcontract.ExecutionLease {
	if ctx == nil {
		return nil
	}
	lease, ok := ctx.Value(materializationLeaseKey{}).(taskcontract.ExecutionLease)
	if !ok {
		return nil
	}
	return &lease
}

// MaterializeLeased is the sink-facing entry point. Authority comes only from
// the execution lease; the lease is revalidated against the control binding and
// canvas binding before the legacy materializer runs. Direct Materialize calls
// remain a migration bridge and are tracked by ID-03.
func (s *Service) MaterializeLeased(ctx context.Context, lease taskcontract.ExecutionLease) error {
	if err := s.ready(); err != nil || ctx == nil {
		return ErrLeaseAuthority
	}
	now := time.Now().UTC()
	if err := lease.Validate(now); err != nil {
		return fmt.Errorf("%w: %v", ErrLeaseAuthority, err)
	}
	if lease.Target.Kind != identity.ResourceKind("canvas") || strings.TrimSpace(lease.Target.ID) == "" {
		return ErrLeaseAuthority
	}
	if !lease.Capabilities.Has(identity.CapabilityRead) || !lease.Capabilities.Has(identity.CapabilityWrite) {
		return ErrLeaseAuthority
	}
	control, err := s.repo.TaskControlBindingForTask(string(lease.TaskID))
	if err != nil || control == nil {
		return ErrLeaseAuthority
	}
	if err := validateLeaseControlBinding(control, lease, now); err != nil {
		return err
	}
	canvasBinding, err := s.repo.CanvasTaskBinding(string(lease.TaskID))
	if err != nil || canvasBinding == nil {
		return ErrLeaseAuthority
	}
	if canvasBinding.OwnerID != lease.Owner.ID || canvasBinding.CanvasID != lease.Target.ID {
		return ErrLeaseAuthority
	}
	record, err := s.repo.Task(string(lease.TaskID))
	if err != nil || record == nil {
		return ErrLeaseAuthority
	}
	if record.UserID != lease.Owner.ID || record.UserID != canvasBinding.OwnerID {
		return ErrLeaseAuthority
	}
	return s.Materialize(withMaterializationLease(ctx, lease), string(lease.TaskID))
}

func validateLeaseControlBinding(binding *model.TaskControlBinding, lease taskcontract.ExecutionLease, now time.Time) error {
	if binding.OwnerKind != string(lease.Owner.Kind) || binding.OwnerID != lease.Owner.ID {
		return ErrLeaseAuthority
	}
	if binding.TargetKind != string(lease.Target.Kind) || binding.TargetID != lease.Target.ID {
		return ErrLeaseAuthority
	}
	if binding.GrantID != lease.GrantID || binding.Epoch != lease.Epoch {
		return ErrLeaseAuthority
	}
	if binding.GrantExpiresAt.IsZero() || !now.Before(binding.GrantExpiresAt) {
		return ErrLeaseAuthority
	}
	var granted identity.CapabilitySet
	if err := json.Unmarshal([]byte(binding.CapabilitiesJSON), &granted); err != nil {
		return ErrLeaseAuthority
	}
	if !granted.Has(identity.CapabilityRead) || !granted.Has(identity.CapabilityWrite) {
		return ErrLeaseAuthority
	}
	if !sameLeaseCapabilities(granted, lease.Capabilities) {
		return ErrLeaseAuthority
	}
	return nil
}

func sameLeaseCapabilities(granted, lease identity.CapabilitySet) bool {
	if len(granted) != len(lease) {
		return false
	}
	for _, capability := range lease {
		if !granted.Has(capability) {
			return false
		}
	}
	return true
}

// materializationAuthority derives the command principal and attributed actor.
// A lease-derived principal is a task-lease system principal: it is not a
// consumer-minted owner and carries only the lease capability snapshot. The
// legacy branch keeps the owner-wide bridge for direct Materialize callers.
func materializationAuthority(binding *model.CanvasTaskBinding, lease *taskcontract.ExecutionLease) (identity.Principal, identity.Principal) {
	origin := identity.Principal{ID: binding.ActorID, OwnerID: binding.OwnerID, ClientID: binding.ClientID}
	if lease != nil {
		principal := identity.Principal{
			ID:           lease.Owner.ID,
			OwnerID:      lease.Owner.ID,
			ClientID:     binding.ClientID,
			Role:         "owner",
			Owner:        lease.Owner,
			Capabilities: lease.Capabilities.Clone(),
		}
		return principal, origin
	}
	// ID-03 legacy bridge: direct Materialize calls still reconstruct owner-wide
	// authority from the binding row. New delivery paths must use
	// MaterializeLeased and never copy this branch.
	principal := identity.Principal{ID: binding.OwnerID, OwnerID: binding.OwnerID, ClientID: binding.ClientID, Role: "owner", Scopes: identity.OwnerScopes()}
	return principal, origin
}
