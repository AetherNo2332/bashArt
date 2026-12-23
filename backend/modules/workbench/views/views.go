// axis: workbench.views | root: T

// Package views projects workbench history rows together with the unified task
// snapshot. It is read-only and never pulls a write-side authority into the
// workbench domain.
package views

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/modules/workbench/api"
)

type store interface {
	ListSubmissions(ctx context.Context, userID string, limit, offset int) ([]api.Submission, int, error)
}

type tasks interface {
	Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskView, error)
}

// Deps is the read-model dependency statement.
type Deps struct {
	Store store
	Tasks tasks
}

// T is the workbench task-list projection facade.
type T struct {
	store store
	tasks tasks
}

// New validates the view dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Tasks == nil {
		return nil, fmt.Errorf("%w: views Store and Tasks are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, tasks: deps.Tasks}, nil
}

// List returns the user's latest workbench submissions and their task snapshots.
func (t *T) List(ctx context.Context, principal api.Principal, limit, offset int) ([]api.TaskItem, int, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return nil, 0, fmt.Errorf("%w: a user principal is required", api.ErrInvalid)
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		return nil, 0, fmt.Errorf("%w: limit must be at most 100", api.ErrInvalid)
	}
	if offset < 0 {
		return nil, 0, fmt.Errorf("%w: offset must be non-negative", api.ErrInvalid)
	}
	rows, total, err := t.store.ListSubmissions(ctx, principal.UserID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	items := make([]api.TaskItem, 0, len(rows))
	for _, row := range rows {
		view, err := t.tasks.Snapshot(ctx, principal, row.TaskID)
		if err != nil {
			return nil, 0, err
		}
		snapshot := view.Snapshot
		if len(snapshot) == 0 {
			encoded, marshalErr := json.Marshal(view)
			if marshalErr != nil {
				return nil, 0, marshalErr
			}
			snapshot = encoded
		}
		items = append(items, api.TaskItem{Submission: row, Task: snapshot})
	}
	return items, total, nil
}
