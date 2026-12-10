package task

// Control-binding construction shared by every submission path that writes a
// TaskControlBinding next to its task row. The builder is pure: it validates
// the authority tuple and returns the row, so callers only own persistence.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

var (
	ErrControlBindingTask   = errors.New("task control: binding requires a persisted task id")
	ErrControlBindingOwner  = errors.New("task control: binding requires a valid owner")
	ErrControlBindingTarget = errors.New("task control: binding requires a valid target")
	ErrControlBindingGrant  = errors.New("task control: binding grant does not authorize the owner and target")
	ErrControlBindingClock  = errors.New("task control: binding requires a clock")
)

// NewControlBinding validates the owner/target/consumer/grant tuple and builds
// the durable binding row. It never guesses a target or fabricates authority:
// a grant that does not cover the owner and target fails closed.
func NewControlBinding(task *model.Task, owner identity.OwnerScope, target TargetRef, consumer ConsumerKind, grant identity.Grant, now time.Time) (*model.TaskControlBinding, error) {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return nil, ErrControlBindingTask
	}
	if !owner.Valid() {
		return nil, ErrControlBindingOwner
	}
	if task.UserID != "" && task.UserID != owner.ID {
		return nil, ErrControlBindingOwner
	}
	if !target.Valid() {
		return nil, ErrControlBindingTarget
	}
	consumer = normalizeConsumer(consumer)
	if consumer == "" {
		return nil, ErrConsumerRequired
	}
	if now.IsZero() {
		return nil, ErrControlBindingClock
	}
	if err := authz.ValidateGrant(grant, now); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrControlBindingGrant, err)
	}
	if grant.Owner != owner || grant.Target != target {
		return nil, ErrControlBindingGrant
	}
	if !grant.Capabilities.Has(identity.CapabilityRead) || !grant.Capabilities.Has(identity.CapabilityWrite) {
		return nil, ErrControlBindingGrant
	}
	capabilities, err := json.Marshal(grant.Capabilities)
	if err != nil {
		return nil, err
	}
	return &model.TaskControlBinding{
		TaskID:            task.ID,
		OwnerKind:         string(owner.Kind),
		OwnerID:           owner.ID,
		TargetKind:        string(target.Kind),
		TargetID:          target.ID,
		ConsumerKind:      string(consumer),
		GrantID:           grant.ID,
		GrantSubject:      grant.Subject,
		CapabilitiesJSON:  string(capabilities),
		Epoch:             grant.Epoch,
		GrantExpiresAt:    grant.ExpiresAt,
		ResolutionVersion: 1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

// GrantForTarget re-authorizes a target through the same registry and
// verification path as Submit and returns the verified identity.Grant. It does
// not persist anything; the caller writes the binding inside its transaction.
func (s *ControlService) GrantForTarget(ctx context.Context, principal identity.Principal, target TargetRef) (identity.Grant, error) {
	if err := s.ready(ctx); err != nil {
		return identity.Grant{}, err
	}
	if err := validatePrincipal(principal); err != nil {
		return identity.Grant{}, err
	}
	if !target.Valid() {
		return identity.Grant{}, ErrTargetRequired
	}
	return s.authorizeIdentityTarget(ctx, principal, target)
}
