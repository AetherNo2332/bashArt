package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/logicalmodel"
)

type modelSelectionResolver func(*logicalmodel.Access, json.RawMessage, string, string) (json.RawMessage, error)
type modelAccess struct {
	groups    *modelaccess.GroupService
	selection modelSelectionResolver
}

func newModelAccess(groups *modelaccess.GroupService, selection modelSelectionResolver) (*modelAccess, error) {
	if groups == nil || selection == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	return &modelAccess{groups, selection}, nil
}
func (h *modelAccess) access(snapshot *modelaccess.GroupAccess) *logicalmodel.Access {
	if h == nil || snapshot == nil {
		return nil
	}
	access := &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
	access.ResolveSelection = func(raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
		return h.selection(access, raw, kind, operation)
	}
	return access
}
func (h *modelAccess) ModelUserAccess(userID string) (*logicalmodel.Access, error) {
	if h == nil || h.groups == nil || h.selection == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	snapshot, err := h.groups.UserAccess(userID)
	if err != nil {
		return nil, err
	}
	return h.access(snapshot), nil
}
func (h *modelAccess) ModelSystemAccess() (*logicalmodel.Access, error) {
	if h == nil || h.groups == nil || h.selection == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	snapshot, err := h.groups.SystemAccess()
	if err != nil {
		return nil, err
	}
	return h.access(snapshot), nil
}
