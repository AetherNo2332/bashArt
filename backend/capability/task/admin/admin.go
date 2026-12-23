// axis: task.admin | root: T

// Package admin is the administrator read projection over one user's tasks. It
// projects one user's task-owned rows into a page. User existence and roles
// stay in identity and are never read or duplicated here; this package owns no
// SQL, no users table and no write path.
package admin

import (
	"context"
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
)

// taskReader is the minimal task-owned read seam. It is declared locally so
// the invariant can be faked in tests without naming an api/deps.go port (G3):
// the concrete dependency is the task store's ListTasks method, injected by
// the module, which scopes every row by userID and never trusts a query owner.
type taskReader interface {
	ListTasks(ctx context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error)
}

// Deps is the administrator read axis's complete dependency statement. It is
// one real external capability: the task-owned page reader.
type Deps struct {
	Reader taskReader
}

// T is the stateless facade of the administrator per-user task read. Its only
// field is an immutable port reference, so every method is safe for concurrent
// use.
type T struct {
	reader taskReader
}

// New validates the reader and freezes it. There is exactly one constructor
// on this capability axis.
func New(deps Deps) (*T, error) {
	if deps.Reader == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "task.admin.wiring", "task admin: Reader is required")
	}
	return &T{reader: deps.Reader}, nil
}

// Tasks returns one page of one user's tasks. It normalizes the administrator
// filter (page defaults to 1, page_size defaults to 20 and is capped at
// MaxTaskPageSize, status is one of the durable task statuses) into the
// existing TaskListQuery and delegates to the task-owned reader. A storage
// failure is classified unavailable; no identity fact is consulted.
func (t *T) Tasks(ctx context.Context, userID string, query api.AdminTaskQuery) (api.TaskListPage, error) {
	if strings.TrimSpace(userID) == "" {
		return api.TaskListPage{}, fmt.Errorf("%w: user id is required", api.ErrInvalid)
	}
	normalized, err := normalizeAdminQuery(query)
	if err != nil {
		return api.TaskListPage{}, err
	}
	page, err := t.reader.ListTasks(ctx, userID, normalized)
	if err != nil {
		return api.TaskListPage{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task admin list unavailable", err)
	}
	if page.Items == nil {
		page.Items = []api.TaskListItem{}
	}
	page.Page = normalized.Page
	page.PageSize = normalized.PageSize
	return page, nil
}

// normalizeAdminQuery validates the public filter and maps it onto the
// existing TaskListQuery. It does not invent a second list DTO: TaskListPage
// and TaskListItem stay owned by api/.
func normalizeAdminQuery(query api.AdminTaskQuery) (api.TaskListQuery, error) {
	status := strings.TrimSpace(query.Status)
	switch status {
	case "", "queued", "running", "succeeded", "failed", "canceled":
	default:
		return api.TaskListQuery{}, fmt.Errorf("%w: status must be one of queued, running, succeeded, failed, canceled", api.ErrInvalid)
	}
	page := query.Page
	if page < 0 {
		return api.TaskListQuery{}, fmt.Errorf("%w: page must be positive", api.ErrInvalid)
	}
	if page == 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize < 0 || pageSize > api.MaxTaskPageSize {
		return api.TaskListQuery{}, fmt.Errorf("%w: page_size must be between 1 and %d", api.ErrInvalid, api.MaxTaskPageSize)
	}
	if pageSize == 0 {
		pageSize = api.DefaultTaskPageSize
	}
	if page-1 > math.MaxInt/pageSize {
		return api.TaskListQuery{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	return api.TaskListQuery{Status: status, Page: page, PageSize: pageSize}, nil
}
