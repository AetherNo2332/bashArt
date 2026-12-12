package adapters

import (
	"context"
	"errors"
	"reflect"

	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

var errDramaRuntimeUnavailable = errors.New("drama runtime unavailable")

// nilOwner also catches typed-nil pointers converted to an interface. A plain
// owner == nil check would let a nil *Runtime/*Service through and panic in the
// owner method.
func nilOwner(owner any) bool {
	if owner == nil {
		return true
	}
	value := reflect.ValueOf(owner)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// TaskSummaryOwner is the task application read capability used by project
// queries. The composition root supplies the process-wide owner; nil fails
// closed instead of producing an empty task list.
type TaskSummaryOwner interface {
	TasksWithOptions(userID string, options taskapp.TaskListOptions) ([]taskmod.Summary, error)
}

func TaskSummaries(owner TaskSummaryOwner, userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
	if nilOwner(owner) {
		return nil, taskapp.ErrUnavailable
	}
	return owner.TasksWithOptions(userID, taskapp.TaskListOptions{Limit: query.Limit, ProjectID: query.ProjectID, ActiveOnly: query.ActiveOnly, WorkbenchKind: query.WorkbenchKind})
}

// DramaBudgetOwner checks the drama production budget before project canvas
// writes. It is resolved by the composition root after the drama runtime exists.
type DramaBudgetOwner interface {
	CheckCanvasBudget(projectID string) error
}

func EnsureDramaBudget(owner DramaBudgetOwner, projectID string) error {
	if nilOwner(owner) {
		return errDramaRuntimeUnavailable
	}
	return owner.CheckCanvasBudget(projectID)
}

// ResourceRepairOwner repairs missing resource dimensions. The owner is the
// process-wide resource service; nil means the repair is skipped, not granted.
type ResourceRepairOwner interface {
	RepairResourceDimensions(context.Context, *model.Resource) bool
}

func RepairResource(owner ResourceRepairOwner, ctx context.Context, resource *model.Resource) bool {
	return !nilOwner(owner) && owner.RepairResourceDimensions(ctx, resource)
}
