package drama

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// TargetRef and control-binding constructors for the drama consumer.
//
// The task control plane owns task identity, status, leases and bindings. This
// file only maps a drama production project to the canonical target ref and
// builds the binding row after ControlService.GrantForTarget has minted the
// grant. internal/drama declares the same kind and consumer; the adapter cannot
// import a business domain, so the literals are pinned by tests on both sides.

var ErrTaskRowRequired = errors.New("drama adapter: persisted task row is required")

// Target returns the canonical task target for a drama production. An empty ID
// is preserved so the control plane can reject it fail-closed.
func Target(projectID string) task.TargetRef {
	return task.TargetRef{Kind: KindDramaProject, ID: strings.TrimSpace(projectID)}
}

// Submission builds the drama consumer submission shape. Target ownership is
// still resolved by the registered authorizer; this constructor never supplies
// an owner.
func Submission(projectID string, kind task.TaskKind, spec task.Spec, idempotency task.IdempotencyKey) task.Submission {
	return task.Submission{
		Kind:        kind,
		Target:      Target(projectID),
		Consumer:    ConsumerDrama,
		Spec:        spec,
		Idempotency: idempotency,
	}
}

// Binding builds the durable task control binding for a persisted drama task
// row and a grant returned by GrantForTarget. The grant must already cover the
// same owner, target and drama consumer capability set, and the task row must
// belong to the granted production.
func Binding(taskRow *model.Task, grant identity.Grant, now time.Time) (*model.TaskControlBinding, error) {
	if grant.Target.Kind != KindDramaProject || strings.TrimSpace(grant.Target.ID) == "" {
		return nil, ErrTargetForbidden
	}
	if taskRow == nil || strings.TrimSpace(taskRow.ID) == "" {
		return nil, ErrTaskRowRequired
	}
	if strings.TrimSpace(taskRow.ProjectID) != strings.TrimSpace(grant.Target.ID) {
		return nil, ErrTargetForbidden
	}
	return task.NewControlBinding(taskRow, grant.Owner, grant.Target, ConsumerDrama, grant, now)
}
