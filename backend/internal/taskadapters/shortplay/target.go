package shortplay

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// TargetRef and control-binding constructors for the shortplay consumer.
//
// The task control plane owns task identity, status, leases and bindings. This
// file only maps a shortplay work ID to the canonical target ref and builds the
// binding row after ControlService.GrantForTarget has minted the grant.

// Target returns the canonical task target for a shortplay work. Empty IDs are
// preserved so the control plane can reject them fail-closed.
func Target(shortplayID string) task.TargetRef {
	return task.TargetRef{Kind: KindShortplay, ID: strings.TrimSpace(shortplayID)}
}

// Submission builds the shortplay consumer submission shape. Target ownership
// is still resolved by the registered authorizer; this constructor never
// supplies an owner.
func Submission(shortplayID string, kind task.TaskKind, spec task.Spec, idempotency task.IdempotencyKey) task.Submission {
	return task.Submission{
		Kind:        kind,
		Target:      Target(shortplayID),
		Consumer:    ConsumerShortplay,
		Spec:        spec,
		Idempotency: idempotency,
	}
}

// Binding builds the durable task control binding for a persisted shortplay
// task row and a grant returned by GrantForTarget. The grant must already
// cover the same owner, target and shortplay consumer capability set.
func Binding(taskRow *model.Task, grant identity.Grant, now time.Time) (*model.TaskControlBinding, error) {
	if grant.Target.Kind != KindShortplay || strings.TrimSpace(grant.Target.ID) == "" {
		return nil, ErrTargetForbidden
	}
	if taskRow == nil {
		return nil, errors.New("shortplay adapter: persisted task row is required")
	}
	return task.NewControlBinding(taskRow, grant.Owner, grant.Target, ConsumerShortplay, grant, now)
}
