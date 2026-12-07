package task

// Narrow persistence ports for the task core.
//
// The control plane owns task state, but it must not import the concrete
// repository package: persistence stays behind these interfaces and is
// injected by the composition root. *repository.Repository satisfies them
// structurally, so callers keep passing the real store.

import (
	"time"

	"yingce/backend/internal/model"
)

// ProviderRequestIDStore backfills an upstream request id from the billing
// order and the provider request log. It only fills empty values.
type ProviderRequestIDStore interface {
	BillingOrder(id string) (*model.BillingOrder, error)
	LatestProviderRequestIDForTask(taskID string) (string, error)
}

// TaskReadStore is the owner-scoped read port used by the task query facade.
type TaskReadStore interface {
	ProviderRequestIDStore
	TaskForUser(userID string, id string) (*model.Task, error)
	TasksWithWorkbenchKind(userID string, limit int, projectID string, activeOnly bool, workbenchKind string) ([]model.Task, error)
	BillingOrdersByTaskIDs(userID string, taskIDs []string) (map[string]model.BillingOrder, error)
	LatestProviderRequestIDsForTasks(taskIDs []string) (map[string]string, error)
}

// CancellationStore is the conditional-write port used by the canceller. The
// status argument makes the transition compare-and-set, so a late worker result
// cannot overwrite a user cancellation.
type CancellationStore interface {
	ProviderRequestIDStore
	TaskForUser(userID string, id string) (*model.Task, error)
	CancelTaskIfStatus(userID string, id string, expected model.TaskStatus, now time.Time, intents ...model.TaskCancellationIntent) (bool, error)
}
