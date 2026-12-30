// axis: task.view | root: T

// Package view serves the one unified task snapshot. Execution facts, the live
// billing order, produced resources and available actions are joined for the
// owner only; another principal receives the same not-found answer as a missing
// task and cannot probe existence.
package view

import (
	"context"
	"fmt"
	"math"
	"strings"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
)

type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
	ListInFlightByTarget(ctx context.Context, userID, targetKind, targetID string) ([]api.TaskSnapshot, error)
	ListTasks(ctx context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error)
}

type billing interface {
	Order(ctx context.Context, orderID string) (billingapi.Order, error)
}

// Deps is the snapshot facade's dependency statement.
type Deps struct {
	Store   store
	Billing billing
}

// T is the snapshot facade.
type T struct {
	store   store
	billing billing
}

// New validates the snapshot dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Billing == nil {
		return nil, fmt.Errorf("%w: snapshot Store and Billing are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, billing: deps.Billing}, nil
}

// Snapshot joins one task's execution, billing, resources and actions.
func (t *T) Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.TaskSnapshot{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	if strings.TrimSpace(taskID) == "" {
		return api.TaskSnapshot{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		return api.TaskSnapshot{}, err
	}
	if snapshot.UserID != principal.UserID {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	if snapshot.Resources == nil {
		snapshot.Resources = []api.TaskResource{}
	}
	if snapshot.Execution.Unbilled {
		// A non-billing control lease has no order to join. Its snapshot keeps
		// the execution facts and advertises no priced action.
		snapshot.Billing = api.Billing{OrderID: "", Status: "none"}
		snapshot.Actions = actionsFor(snapshot)
		return snapshot, nil
	}
	if strings.TrimSpace(snapshot.Billing.OrderID) == "" {
		return api.TaskSnapshot{}, fmt.Errorf("%w: task has no billing order", api.ErrBillingUnavailable)
	}
	order, err := t.billing.Order(ctx, snapshot.Billing.OrderID)
	if err != nil || order.ID == "" || order.ID != snapshot.Billing.OrderID || order.UserID != snapshot.UserID {
		return api.TaskSnapshot{}, fmt.Errorf("%w: billing order evidence is missing or inconsistent", api.ErrBillingUnavailable)
	}
	snapshot.Billing.Status = order.Status
	snapshot.Billing.Amount = order.ReservedMicrocredits
	snapshot.Billing.Charged = order.ActualMicrocredits
	snapshot.Billing.Refunded = order.RefundedMicrocredits
	snapshot.Actions = actionsFor(snapshot)
	return snapshot, nil
}

// InFlight lists the caller's non-terminal tasks for one target. It is the
// trusted occupancy read for delete gates: a nil-error empty slice is clear,
// a non-empty slice is occupied and any error is unknown (fail-closed; never
// interpret an error as clear). The read is owner-scoped and complete: there
// is no page that could hide an in-flight task behind a page boundary.
func (t *T) InFlight(ctx context.Context, principal api.Principal, target api.Target) ([]api.TaskSnapshot, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return nil, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	if strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return nil, fmt.Errorf("%w: target kind and id are required", api.ErrInvalid)
	}
	tasks, err := t.store.ListInFlightByTarget(ctx, principal.UserID, target.Kind, target.ID)
	if err != nil {
		return nil, err
	}
	if tasks == nil {
		return []api.TaskSnapshot{}, nil
	}
	return tasks, nil
}

// ListTasks returns one owner-scoped page of the caller's tasks. The owner is
// always the authenticated principal; no query field can widen the scope and
// every row the store returns is filtered by that owner. Filters use the
// existing task model: canvas tasks are Target{Kind: "canvas", ID: canvasID},
// type is the frozen task type, logical_model_id is the frozen logical model
// and model is the frozen routed provider model key. All supplied filters are
// ANDed.
func (t *T) ListTasks(ctx context.Context, principal api.Principal, query api.TaskListQuery) (api.TaskListPage, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.TaskListPage{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	normalized, err := normalizeListQuery(query)
	if err != nil {
		return api.TaskListPage{}, err
	}
	page, err := t.store.ListTasks(ctx, principal.UserID, normalized)
	if err != nil {
		return api.TaskListPage{}, err
	}
	if page.Items == nil {
		page.Items = []api.TaskListItem{}
	}
	for i := range page.Items {
		if page.Items[i].Resources == nil {
			page.Items[i].Resources = []api.TaskResource{}
		}
	}
	page.Page = normalized.Page
	page.PageSize = normalized.PageSize
	return page, nil
}

// normalizeListQuery validates the public filters and resolves the canvas
// scope into the existing task target model. Pagination defaults are applied
// here; the store receives only normalized values.
func normalizeListQuery(query api.TaskListQuery) (api.TaskListQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	switch query.Status {
	case "", "queued", "running", "succeeded", "failed", "canceled":
	default:
		return api.TaskListQuery{}, fmt.Errorf("%w: status must be one of queued, running, succeeded, failed, canceled", api.ErrInvalid)
	}
	query.CanvasID = strings.TrimSpace(query.CanvasID)
	query.TargetKind = strings.TrimSpace(query.TargetKind)
	query.TargetID = strings.TrimSpace(query.TargetID)
	query.ConsumerKind = strings.TrimSpace(query.ConsumerKind)
	query.Type = strings.TrimSpace(query.Type)
	query.Capability = strings.TrimSpace(query.Capability)
	query.LogicalModelID = strings.TrimSpace(query.LogicalModelID)
	query.Model = strings.TrimSpace(query.Model)
	query.Keyword = strings.TrimSpace(query.Keyword)
	if query.CanvasID != "" {
		if query.TargetKind != "" && query.TargetKind != "canvas" {
			return api.TaskListQuery{}, fmt.Errorf("%w: canvas_id conflicts with target_kind %q", api.ErrInvalid, query.TargetKind)
		}
		if query.TargetID != "" && query.TargetID != query.CanvasID {
			return api.TaskListQuery{}, fmt.Errorf("%w: canvas_id conflicts with target_id", api.ErrInvalid)
		}
		query.TargetKind = "canvas"
		query.TargetID = query.CanvasID
		query.CanvasID = ""
	}
	if query.Page < 0 {
		return api.TaskListQuery{}, fmt.Errorf("%w: page must be positive", api.ErrInvalid)
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.PageSize < 0 || query.PageSize > api.MaxTaskPageSize {
		return api.TaskListQuery{}, fmt.Errorf("%w: page_size must be between 1 and %d", api.ErrInvalid, api.MaxTaskPageSize)
	}
	if query.PageSize == 0 {
		query.PageSize = api.DefaultTaskPageSize
	}
	if query.Page-1 > math.MaxInt/query.PageSize {
		return api.TaskListQuery{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	return query, nil
}

func actionsFor(snapshot api.TaskSnapshot) []api.Action {
	status := strings.ToLower(snapshot.Execution.Status)
	actions := []api.Action{{Name: "view", Enabled: true}}
	switch status {
	case "queued", "running":
		actions = append(actions, api.Action{Name: "cancel", Enabled: true})
	case "failed", "canceled", "cancelled":
		if snapshot.Execution.Unbilled {
			actions = append(actions, api.Action{Name: "retry", Enabled: false,
				Reason: "control lease carries no billing order"})
		} else if snapshot.Billing.Status == "refunded" {
			actions = append(actions, api.Action{Name: "retry", Enabled: false,
				Reason: "refunded work requires a new authorized submission"})
		} else if snapshot.Billing.Status != "reserved" && snapshot.Billing.Status != "running" {
			// Only an in-flight hold can back a retry; a settled or uncertain
			// order cannot be settled again and must not advertise a retry.
			actions = append(actions, api.Action{Name: "retry", Enabled: false,
				Reason: "billing order is not an in-flight retry base"})
		} else {
			actions = append(actions, api.Action{Name: "retry", Enabled: true})
		}
	case "succeeded":
		actions = append(actions, api.Action{Name: "download", Enabled: len(snapshot.Resources) > 0})
	}
	return actions
}
