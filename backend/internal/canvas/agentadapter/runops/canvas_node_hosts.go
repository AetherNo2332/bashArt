package runops

import (
	"encoding/json"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// NodeHostHooks are the shared signed-selection and model authorities. The
// adapter only projects storage records; it never validates a token itself.
type NodeHostHooks struct {
	Resolve func(*repository.Repository, string, string) (NodeSelection, error)
	Issue   func(string, string) (string, error)
	Models  func(*repository.Repository) (*logicalmodel.Runtime, error)
}

type canvasNodeHosts struct {
	repo   *repository.Repository
	userID string
	models *logicalmodel.Runtime
	hooks  NodeHostHooks
}

func NewCanvasNodeHosts(hooks NodeHostHooks) func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
	return func(tx *repository.Repository, userID string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
		if tx == nil || hooks.Models == nil || hooks.Resolve == nil || hooks.Issue == nil {
			return nil, nil, ErrUnavailable
		}
		runtime, err := hooks.Models(tx)
		if err != nil {
			return nil, nil, err
		}
		if runtime == nil {
			return nil, nil, logicalmodel.ErrRuntimeUnavailable
		}
		port := &canvasNodeHosts{tx, userID, runtime, hooks}
		return &NodeIdentityHost{Port: port}, &NodeProjectionHost{Port: port}, nil
	}
}

func (h *canvasNodeHosts) ResolveNodeSelection(token string) (NodeSelection, error) {
	if h == nil || h.hooks.Resolve == nil {
		return NodeSelection{}, ErrUnavailable
	}
	return h.hooks.Resolve(h.repo, h.userID, token)
}

func (h *canvasNodeHosts) IssueNodeSelection(id string) (string, error) {
	if h == nil || h.hooks.Issue == nil {
		return "", ErrUnavailable
	}
	return h.hooks.Issue(h.userID, id)
}

func (h *canvasNodeHosts) NodeRecord(id string) (NodeRecord, error) {
	if h == nil || h.repo == nil {
		return NodeRecord{}, ErrUnavailable
	}
	row, err := h.repo.ChannelModel(id)
	if err != nil {
		return NodeRecord{}, err
	}
	if row == nil {
		return NodeRecord{}, ErrUnavailable
	}
	return NodeRecord{NodeModelRecord: canvasruntime.NodeModelRecord{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, DisplayName: row.DisplayName, ChannelLabel: row.ChannelLabel}, Enabled: row.Enabled, Capability: row.Capability}, nil
}

func (h *canvasNodeHosts) NodeRecordByKey(channel, key string) (canvasruntime.NodeModelRecord, error) {
	if h == nil || h.repo == nil {
		return canvasruntime.NodeModelRecord{}, ErrUnavailable
	}
	row, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return canvasruntime.NodeModelRecord{}, err
	}
	if row == nil {
		return canvasruntime.NodeModelRecord{}, ErrUnavailable
	}
	return canvasruntime.NodeModelRecord{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, DisplayName: row.DisplayName, ChannelLabel: row.ChannelLabel}, nil
}

func (h *canvasNodeHosts) NodeMissing(err error) bool {
	return h != nil && h.repo != nil && h.repo.IsMissing(err)
}

func (h *canvasNodeHosts) LogicalProjection(id string) (LogicalProjection, error) {
	access, err := h.access()
	if err != nil {
		return LogicalProjection{}, err
	}
	raw, err := h.models.RouteCatalogStateRaw()
	if err != nil {
		return LogicalProjection{}, err
	}
	catalog, err := logicalmodel.DecodeRouteCatalogState(raw)
	if err != nil {
		return LogicalProjection{}, err
	}
	item, found := catalog.Models[id]
	raw, err = h.models.PublicLogicalModelsStateRaw(access, nil)
	if err != nil {
		return LogicalProjection{}, err
	}
	var visible []logicalmodel.PublicLogicalModel
	if err = json.Unmarshal(raw, &visible); err != nil {
		return LogicalProjection{}, err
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
		return LogicalProjection{}, err
	}
	spec, err := json.Marshal(item.ProductSpec)
	return LogicalProjection{Found: found, Visible: allowed, Spec: spec, Defaults: defaults}, err
}

func (h *canvasNodeHosts) ChannelProjection(channel, key string) (ChannelProjection, error) {
	access, err := h.access()
	if err != nil {
		return ChannelProjection{}, err
	}
	row, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return ChannelProjection{}, err
	}
	if row == nil {
		return ChannelProjection{}, ErrUnavailable
	}
	value := ChannelProjection{ChannelID: row.ChannelID, Capability: row.Capability, Enabled: row.Enabled, Visible: access != nil && access.AllowsChannel != nil && access.AllowsChannel(row.ChannelID)}
	if !value.Enabled || !value.Visible {
		return value, nil
	}
	value.Profile, err = normalizedChannelCapability(h.models, row)
	return value, err
}

func (h *canvasNodeHosts) NodeDisplayName(token string) (string, error) {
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

func (h *canvasNodeHosts) access() (*logicalmodel.Access, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return nil, ErrUnavailable
	}
	value, err := canvasruntime.SelectionAccess(h.repo, h.userID)
	if err != nil {
		return nil, err
	}
	return selectionAccessSnapshot(value), nil
}

func selectionAccessSnapshot(value *canvasruntime.SelectionAdmission) *logicalmodel.Access {
	if value == nil {
		return nil
	}
	snapshot := modelaccess.SelectionSnapshotAccess(value.UserID, value.Group, value.Admin, value.ChannelIDs)
	return &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
}

func normalizedChannelCapability(runtime *logicalmodel.Runtime, item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	if runtime == nil || item == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	state := logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON, Deleted: item.DeletedAt.Valid, DeletedAt: item.DeletedAt.Time}
	for _, tier := range item.PriceTiers {
		state.Tiers = append(state.Tiers, logicalmodel.StateTierWire{Record: tier, SelectorJSON: tier.SelectorJSON, Cost: tier.CostPricing, Deleted: tier.DeletedAt.Valid, DeletedAt: tier.DeletedAt.Time})
	}
	raw, err := json.Marshal(struct {
		*model.ChannelModel
		RuntimeState *logicalmodel.StateChannelWire `json:"runtimeState,omitempty"`
	}{item, &state})
	if err != nil {
		return nil, err
	}
	raw, err = runtime.NormalizedChannelModelCapabilityRaw(raw)
	if err != nil {
		return nil, err
	}
	var profile *generation.ModelCapabilityConfig
	err = logicalmodel.DecodeStateJSON(raw, &profile)
	return profile, err
}

func (h *canvasNodeHosts) LogicalVideoProfile(id string) (VideoProfile, error) {
	if h == nil || h.models == nil {
		return VideoProfile{}, ErrUnavailable
	}
	raw, err := h.models.RouteCatalogStateRaw()
	if err != nil {
		return VideoProfile{}, err
	}
	snapshot, err := logicalmodel.DecodeRouteCatalogState(raw)
	if err != nil {
		return VideoProfile{}, err
	}
	item, ok := snapshot.Models[id]
	if !ok {
		return VideoProfile{}, kernel.InvalidModelSelection("指定的逻辑模型不存在")
	}
	return VideoProfile{Operations: item.ProductSpec.Operations}, nil
}

func (h *canvasNodeHosts) ChannelVideoProfile(channel, key string) (VideoProfile, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return VideoProfile{}, ErrUnavailable
	}
	item, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		mapped := kernel.NewModelError(kernel.ErrCodeInvalidModelSelection, "指定的模型不存在")
		mapped.Cause = err
		return VideoProfile{}, mapped
	}
	profile, err := normalizedChannelCapability(h.models, item)
	if err != nil {
		return VideoProfile{}, err
	}
	if profile == nil || profile.Video == nil {
		return VideoProfile{}, kernel.ModelCapabilityNotSupported("所选模型与视频生成能力不匹配")
	}
	return VideoProfile{Operations: profile.Video.Operations, DefaultOperation: profile.Video.DefaultOperation}, nil
}

func (h *canvasNodeHosts) VisionBudget(channel, key string) (VisionBudget, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return VisionBudget{}, ErrUnavailable
	}
	if channel == "" || key == "" {
		return VisionBudget{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	item, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil || item == nil {
		return VisionBudget{}, kernel.BadAuthRequest("看图渠道模型不可用")
	}
	profile, err := normalizedChannelCapability(h.models, item)
	if err != nil || profile == nil || profile.Text == nil {
		return VisionBudget{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	return ResolveVisionBudget(profile)
}

var _ NodeIdentityPort = (*canvasNodeHosts)(nil)
var _ NodeProjectionPort = (*canvasNodeHosts)(nil)
