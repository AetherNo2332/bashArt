package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
)

type step17CanvasNodeHooks struct {
	Resolve func(*repository.Repository, string, string) (runops.NodeSelection, error)
	Issue   func(string, string) (string, error)
	Models  func(*repository.Repository) (*logicalmodel.Runtime, error)
}
type step17CanvasNodes struct {
	repo   *repository.Repository
	userID string
	models *logicalmodel.Runtime
	hooks  step17CanvasNodeHooks
}

func newStep17CanvasNodeHosts(hooks step17CanvasNodeHooks) func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
	return func(tx *repository.Repository, userID string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
		if tx == nil || hooks.Models == nil || hooks.Resolve == nil || hooks.Issue == nil {
			return nil, nil, runops.ErrUnavailable
		}
		runtime, err := hooks.Models(tx)
		if err != nil {
			return nil, nil, err
		}
		if runtime == nil {
			return nil, nil, logicalmodel.ErrRuntimeUnavailable
		}
		port := &step17CanvasNodes{tx, userID, runtime, hooks}
		return &runops.NodeIdentityHost{Port: port}, &runops.NodeProjectionHost{Port: port}, nil
	}
}
func (h *step17CanvasNodes) ResolveNodeSelection(token string) (runops.NodeSelection, error) {
	if h == nil || h.hooks.Resolve == nil {
		return runops.NodeSelection{}, runops.ErrUnavailable
	}
	return h.hooks.Resolve(h.repo, h.userID, token)
}
func (h *step17CanvasNodes) IssueNodeSelection(id string) (string, error) {
	if h == nil || h.hooks.Issue == nil {
		return "", runops.ErrUnavailable
	}
	return h.hooks.Issue(h.userID, id)
}
func (h *step17CanvasNodes) NodeRecord(id string) (runops.NodeRecord, error) {
	if h == nil || h.repo == nil {
		return runops.NodeRecord{}, runops.ErrUnavailable
	}
	row, err := h.repo.ChannelModel(id)
	if err != nil {
		return runops.NodeRecord{}, err
	}
	if row == nil {
		return runops.NodeRecord{}, runops.ErrUnavailable
	}
	return runops.NodeRecord{NodeModelRecord: canvasruntime.NodeModelRecord{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, DisplayName: row.DisplayName, ChannelLabel: row.ChannelLabel}, Enabled: row.Enabled, Capability: row.Capability}, nil
}
func (h *step17CanvasNodes) NodeRecordByKey(channel, key string) (canvasruntime.NodeModelRecord, error) {
	if h == nil || h.repo == nil {
		return canvasruntime.NodeModelRecord{}, runops.ErrUnavailable
	}
	row, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return canvasruntime.NodeModelRecord{}, err
	}
	if row == nil {
		return canvasruntime.NodeModelRecord{}, runops.ErrUnavailable
	}
	return canvasruntime.NodeModelRecord{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, DisplayName: row.DisplayName, ChannelLabel: row.ChannelLabel}, nil
}
func (h *step17CanvasNodes) NodeMissing(err error) bool {
	return h != nil && h.repo != nil && h.repo.IsMissing(err)
}
func (h *step17CanvasNodes) LogicalProjection(id string) (runops.LogicalProjection, error) {
	access, err := h.access()
	if err != nil {
		return runops.LogicalProjection{}, err
	}
	raw, err := h.models.RouteCatalogStateRaw()
	if err != nil {
		return runops.LogicalProjection{}, err
	}
	catalog, err := logicalmodel.DecodeRouteCatalogState(raw)
	if err != nil {
		return runops.LogicalProjection{}, err
	}
	item, found := catalog.Models[id]
	raw, err = h.models.PublicLogicalModelsStateRaw(access, nil)
	if err != nil {
		return runops.LogicalProjection{}, err
	}
	var visible []logicalmodel.PublicLogicalModel
	if err = json.Unmarshal(raw, &visible); err != nil {
		return runops.LogicalProjection{}, err
	}
	allowed := false
	for _, row := range visible {
		if row.ID == id {
			allowed = true
			break
		}
	}
	defaults, err := json.Marshal(item.Defaults)
	if err != nil {
		return runops.LogicalProjection{}, err
	}
	spec, err := json.Marshal(item.ProductSpec)
	return runops.LogicalProjection{Found: found, Visible: allowed, Spec: spec, Defaults: defaults}, err
}
func (h *step17CanvasNodes) ChannelProjection(channel, key string) (runops.ChannelProjection, error) {
	access, err := h.access()
	if err != nil {
		return runops.ChannelProjection{}, err
	}
	row, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return runops.ChannelProjection{}, err
	}
	if row == nil {
		return runops.ChannelProjection{}, runops.ErrUnavailable
	}
	value := runops.ChannelProjection{ChannelID: row.ChannelID, Capability: row.Capability, Enabled: row.Enabled, Visible: access != nil && access.AllowsChannel != nil && access.AllowsChannel(row.ChannelID)}
	if !value.Enabled || !value.Visible {
		return value, nil
	}
	value.Profile, err = step17CanvasNormalizedCapability(h.models, row)
	return value, err
}
func (h *step17CanvasNodes) NodeDisplayName(token string) (string, error) {
	selected, err := h.ResolveNodeSelection(token)
	if err != nil {
		return "", err
	}
	access, err := h.access()
	if err != nil {
		return "", err
	}
	if selected.LogicalModelID != "" {
		raw, err := h.models.PublicLogicalModelsStateRaw(access, nil)
		if err != nil {
			return "", err
		}
		var rows []logicalmodel.PublicLogicalModel
		if err = json.Unmarshal(raw, &rows); err != nil {
			return "", err
		}
		for _, row := range rows {
			if row.ID == selected.LogicalModelID {
				return row.Name, nil
			}
		}
		return "", nil
	}
	raw, err := h.models.ModelCatalogStateRaw(access, nil)
	if err != nil {
		return "", err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return "", err
	}
	for _, channel := range catalog.Channels {
		if channel.ID != selected.ChannelID {
			continue
		}
		for _, row := range channel.Models {
			if row.ModelKey == selected.ModelKey {
				return row.DisplayName, nil
			}
		}
	}
	return "", nil
}
func (h *step17CanvasNodes) access() (*logicalmodel.Access, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return nil, runops.ErrUnavailable
	}
	value, err := canvasruntime.SelectionAccess(h.repo, h.userID)
	if err != nil {
		return nil, err
	}
	snapshot := step17CanvasSelectionAccess(value)
	return snapshot, nil
}
