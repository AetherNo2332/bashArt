// axis: task.logs | root: T

// Package logs serves the owner-scoped read of one task's durable run log. The
// authenticated principal must own the durable task row; a foreign or missing
// task answers the same ErrNotFound, so the read never discloses existence.
// Pagination is normalized here and the store only receives validated values.
package logs

import (
	"context"
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/task/api"
)

type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
	ListTaskLogs(ctx context.Context, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error)
}

// Deps is the log facade's dependency statement.
type Deps struct {
	Store store
}

// T is the log facade.
type T struct {
	store store
}

// New validates the log dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil {
		return nil, fmt.Errorf("%w: log Store is required", api.ErrInvalid)
	}
	return &T{store: deps.Store}, nil
}

// TaskLogs returns one owner-scoped page of the task's durable run log. A
// foreign or missing task is ErrNotFound; dashboard filters are not guessed
// from the query and the owner is always the authenticated principal.
func (t *T) TaskLogs(ctx context.Context, principal api.Principal, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.TaskLogPage{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.TaskLogPage{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	normalized, err := normalizeQuery(query)
	if err != nil {
		return api.TaskLogPage{}, err
	}
	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		return api.TaskLogPage{}, err
	}
	if snapshot.UserID != principal.UserID {
		return api.TaskLogPage{}, api.ErrNotFound
	}
	page, err := t.store.ListTaskLogs(ctx, taskID, normalized)
	if err != nil {
		return api.TaskLogPage{}, err
	}
	if page.Items == nil {
		page.Items = []api.TaskLogEntry{}
	}
	page.Page = normalized.Page
	page.PageSize = normalized.PageSize
	return page, nil
}

// normalizeQuery applies the single log pagination default and validation
// rule. The store receives only positive, in-range values.
func normalizeQuery(query api.TaskLogQuery) (api.TaskLogQuery, error) {
	if query.Page < 0 {
		return api.TaskLogQuery{}, fmt.Errorf("%w: page must be positive", api.ErrInvalid)
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.PageSize < 0 || query.PageSize > api.MaxTaskLogPageSize {
		return api.TaskLogQuery{}, fmt.Errorf("%w: page_size must be between 1 and %d", api.ErrInvalid, api.MaxTaskLogPageSize)
	}
	if query.PageSize == 0 {
		query.PageSize = api.DefaultTaskLogPageSize
	}
	if query.Page-1 > math.MaxInt/query.PageSize {
		return api.TaskLogQuery{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	return query, nil
}
