package application

import (
	"encoding/json"

	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	"yingce/backend/internal/workbench"
)

// EcommerceGate is the narrow admission surface used by workbench tasks.
type EcommerceGate interface {
	RequireOwnedEcommerceProject(string, string) error
	RequireTaskGenerationFeaturesRaw(string, string, string, string, string, json.RawMessage) error
}

// TaskSummaryOwner lists tasks with the task runtime's existing filters.
type TaskSummaryOwner interface {
	TasksWithOptions(string, taskapp.TaskListOptions) ([]taskmod.Summary, error)
}

// WorkbenchOptions keeps the repository and late-bound owners explicit; both
// owners are resolved per call so the task runtime may be published later.
type WorkbenchOptions struct {
	Repository *repository.Repository
	Ecommerce  func() EcommerceGate
	Tasks      func() TaskSummaryOwner
}

// Workbench adapts workbench resolution and task summaries to the platform.
type Workbench struct {
	repo      *repository.Repository
	ecommerce func() EcommerceGate
	tasks     func() TaskSummaryOwner
}

var _ WorkbenchPort = (*Workbench)(nil)

func NewWorkbench(o WorkbenchOptions) (*Workbench, error) {
	if o.Repository == nil || o.Ecommerce == nil || o.Tasks == nil {
		return nil, ErrApplicationUnavailable
	}
	return &Workbench{repo: o.Repository, ecommerce: o.Ecommerce, tasks: o.Tasks}, nil
}

func (w *Workbench) RequireOwnedEcommerceProject(userID, projectID string) error {
	if w == nil || w.ecommerce == nil {
		return ErrApplicationUnavailable
	}
	gate := w.ecommerce()
	if gate == nil {
		return ErrApplicationUnavailable
	}
	return gate.RequireOwnedEcommerceProject(userID, projectID)
}

func (w *Workbench) RequireTaskGenerationFeaturesRaw(userID, projectID, taskType, operation, kind string, raw json.RawMessage) error {
	if w == nil || w.ecommerce == nil {
		return ErrApplicationUnavailable
	}
	gate := w.ecommerce()
	if gate == nil {
		return ErrApplicationUnavailable
	}
	return gate.RequireTaskGenerationFeaturesRaw(userID, projectID, taskType, operation, kind, raw)
}

func (w *Workbench) ResolveWorkbenchTask(userID string, req workbench.TaskInput) (*workbench.TaskResolution, error) {
	if w == nil || w.repo == nil {
		return nil, ErrApplicationUnavailable
	}
	return workbench.New(w.repo, nil, nil).ResolveTask(userID, req)
}

func (w *Workbench) WorkbenchTasks(userID, kind string, activeOnly bool, limit int) ([]taskmod.Summary, error) {
	if w == nil || w.tasks == nil {
		return nil, ErrApplicationUnavailable
	}
	owner := w.tasks()
	if owner == nil {
		return nil, ErrApplicationUnavailable
	}
	return owner.TasksWithOptions(userID, taskapp.TaskListOptions{Limit: limit, ActiveOnly: activeOnly, WorkbenchKind: kind})
}
