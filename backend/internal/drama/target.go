package drama

import (
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// Control-plane identity for drama submissions. These values must match the
// authorizer and sink registrations in taskadapters/drama; declaring them here
// keeps a submission path from re-typing string literals.

// KindProject is the registered task target kind for drama productions.
const KindProject = identity.ResourceKind("drama_project")

// Consumer is the task consumer kind routed to the drama result sink.
const Consumer = task.ConsumerKind("drama")

// TargetForProject is the control-plane target of one drama production. The
// project ID must come from an already-authorized production; this function
// does not validate ownership.
func TargetForProject(projectID string) task.TargetRef {
	return task.TargetRef{Kind: KindProject, ID: strings.TrimSpace(projectID)}
}

// NewControlBinding builds the durable authority row for a drama submission.
// The target is the task's own project, the consumer is always drama, and the
// grant must cover the owner and target; task.NewControlBinding enforces the
// remaining invariants. Callers write the row in the same transaction as the
// task and the drama job.
func NewControlBinding(taskRow *model.Task, owner identity.OwnerScope, grant identity.Grant, now time.Time) (*model.TaskControlBinding, error) {
	if taskRow == nil {
		return nil, task.ErrControlBindingTask
	}
	target := TargetForProject(taskRow.ProjectID)
	if !target.Valid() {
		return nil, task.ErrControlBindingTarget
	}
	return task.NewControlBinding(taskRow, owner, target, Consumer, grant, now)
}
