package ecommerce

import (
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// ProjectTarget is the canonical task target for an ecommerce project.
func ProjectTarget(projectID string) task.TargetRef {
	return task.TargetRef{Kind: KindEcommerceProject, ID: strings.TrimSpace(projectID)}
}

// BindingRequest is the authority tuple for one ecommerce task binding.
// Authority comes only from the minted principal and grant; callers cannot
// supply an owner id.
type BindingRequest struct {
	Task              *model.Task
	Principal         identity.Principal
	Grant             identity.Grant
	ProjectID         string
	ResolutionVersion int64
	Now               time.Time
}

// NewProjectBinding builds the task control binding for an ecommerce project.
// It fails closed on an empty principal/owner, a grant for another owner or
// target, or a missing task, so no ecommerce submission can persist a binding
// that does not authorize the same tuple the authorizer minted.
func NewProjectBinding(req BindingRequest) (*model.TaskControlBinding, error) {
	target := ProjectTarget(req.ProjectID)
	if !target.Valid() {
		return nil, ErrTargetForbidden
	}
	owner := effectiveOwner(req.Principal)
	if strings.TrimSpace(req.Principal.Subject()) == "" || !owner.Valid() {
		return nil, ErrPrincipalRequired
	}
	if req.Grant.Owner != owner || req.Grant.Target != target {
		return nil, ErrTargetForbidden
	}
	if req.Task != nil && req.Task.ProjectID != "" && strings.TrimSpace(req.Task.ProjectID) != target.ID {
		return nil, ErrTargetForbidden
	}
	binding, err := task.NewControlBinding(req.Task, owner, target, ConsumerEcommerce, req.Grant, req.Now)
	if err != nil {
		return nil, err
	}
	if req.ResolutionVersion > 0 {
		binding.ResolutionVersion = req.ResolutionVersion
	}
	return binding, nil
}
