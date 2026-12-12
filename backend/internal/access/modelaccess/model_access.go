package modelaccess

import (
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
)

// SelectionResolver resolves a raw model selection against the projected
// logical access. It is supplied by the composition root so this package keeps
// no dependency on task or catalog runtimes.
type SelectionResolver func(*logicalmodel.Access, json.RawMessage, string, string) (json.RawMessage, error)

// AccessProjector projects group access snapshots into logicalmodel access
// values. It is the only adapter from GroupService to logicalmodel.Access.
type AccessProjector struct {
	groups    *GroupService
	selection SelectionResolver
}

// NewAccessProjector binds group access to a selection resolver. Both are
// required; a missing dependency fails closed with ErrGroupsUnavailable.
func NewAccessProjector(groups *GroupService, selection SelectionResolver) (*AccessProjector, error) {
	if groups == nil || selection == nil {
		return nil, ErrGroupsUnavailable
	}
	return &AccessProjector{groups: groups, selection: selection}, nil
}

func (h *AccessProjector) access(snapshot *GroupAccess) *logicalmodel.Access {
	if h == nil || snapshot == nil {
		return nil
	}
	access := &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
	access.ResolveSelection = func(raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
		return h.selection(access, raw, kind, operation)
	}
	return access
}

func (h *AccessProjector) ModelUserAccess(userID string) (*logicalmodel.Access, error) {
	if h == nil || h.groups == nil || h.selection == nil {
		return nil, ErrGroupsUnavailable
	}
	snapshot, err := h.groups.UserAccess(userID)
	if err != nil {
		return nil, err
	}
	return h.access(snapshot), nil
}

func (h *AccessProjector) ModelSystemAccess() (*logicalmodel.Access, error) {
	if h == nil || h.groups == nil || h.selection == nil {
		return nil, ErrGroupsUnavailable
	}
	snapshot, err := h.groups.SystemAccess()
	if err != nil {
		return nil, err
	}
	return h.access(snapshot), nil
}
