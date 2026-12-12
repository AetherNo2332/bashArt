package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
)

type step17MediaModels struct {
	repo    *repository.Repository
	runtime *logicalmodel.Runtime
	key     func() ([]byte, error)
}

func newStep17MediaModels(tx *repository.Repository, runtime *logicalmodel.Runtime, key func() ([]byte, error)) (*step17MediaModels, error) {
	if tx == nil || runtime == nil || key == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return &step17MediaModels{tx, runtime, key}, nil
}
func (h *step17MediaModels) SigningKey() ([]byte, error) {
	if h == nil || h.key == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return h.key()
}
func (h *step17MediaModels) access(userID string, system bool) (*logicalmodel.Access, error) {
	if h == nil || h.repo == nil || h.runtime == nil {
		return nil, mediaflow.ErrUnavailable
	}
	var snapshot *modelaccess.GroupAccess
	var err error
	if system {
		snapshot, err = modelaccess.SystemAccessFromStore(accessstore.New(h.repo))
	} else {
		snapshot, err = modelaccess.UserAccessFromStore(accessstore.New(h.repo), userID)
	}
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return &logicalmodel.Access{AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}, nil
}
func (h *step17MediaModels) SelectionRecord(userID, id string) (mediaflow.SelectionRecord, error) {
	if h == nil || h.repo == nil {
		return mediaflow.SelectionRecord{}, mediaflow.ErrUnavailable
	}
	item, err := h.repo.ChannelModel(id)
	if err != nil {
		return mediaflow.SelectionRecord{}, step17MediaError(h.repo, err)
	}
	if item == nil {
		return mediaflow.SelectionRecord{}, mediaflow.ErrMissing
	}
	record := mediaflow.SelectionRecord{ID: item.ID, ChannelID: item.ChannelID, ModelKey: item.ModelKey, ModelEnabled: item.Enabled}
	channel, err := h.repo.SystemChannel(item.ChannelID)
	if err != nil {
		if h.repo.IsMissing(err) {
			return record, nil
		}
		return record, err
	}
	if channel == nil {
		return record, nil
	}
	record.ChannelExists, record.ChannelEnabled = true, channel.Enabled
	access, err := h.access(userID, false)
	if err != nil {
		return record, err
	}
	record.Allowed = access.AllowsChannel(channel.ID)
	return record, nil
}
func (h *step17MediaModels) CatalogRaw(userID string, system bool) (json.RawMessage, error) {
	a, err := h.access(userID, system)
	if err != nil {
		return nil, err
	}
	return h.runtime.ModelCatalogStateRaw(a, nil)
}
func (h *step17MediaModels) LogicalModelsRaw(userID string, system bool) (json.RawMessage, error) {
	a, err := h.access(userID, system)
	if err != nil {
		return nil, err
	}
	return h.runtime.PublicLogicalModelsStateRaw(a, nil)
}
func (h *step17MediaModels) QuoteRaw(userID string, request json.RawMessage) (json.RawMessage, error) {
	if h == nil || h.runtime == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return h.runtime.PrepareChannelModelQuoteRaw(userID, request)
}
func (h *step17MediaModels) ProjectDefault(userID, canvasID, mode string) (string, error) {
	if h == nil || h.repo == nil {
		return "", mediaflow.ErrUnavailable
	}
	canvas, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return "", err
	}
	if canvas.ProjectID == "" {
		return "", nil
	}
	project, err := h.repo.ProjectForUser(userID, canvas.ProjectID)
	if err != nil {
		return "", err
	}
	if mode == "video" {
		return project.DefaultVideoModel, nil
	}
	return project.DefaultImageModel, nil
}
func (h *step17MediaModels) CapabilityRaw(channelID, key string) (json.RawMessage, error) {
	if h == nil || h.repo == nil || h.runtime == nil {
		return nil, mediaflow.ErrUnavailable
	}
	item, err := h.repo.ChannelModelByKey(channelID, key)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, mediaflow.ErrMissing
	}

	state := logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON, Deleted: item.DeletedAt.Valid, DeletedAt: item.DeletedAt.Time}
	for _, tier := range item.PriceTiers {
		state.Tiers = append(state.Tiers, logicalmodel.StateTierWire{Record: tier, SelectorJSON: tier.SelectorJSON, Cost: tier.CostPricing, Deleted: tier.DeletedAt.Valid, DeletedAt: tier.DeletedAt.Time})
	}
	raw, err := json.Marshal(struct {
		RuntimeState *logicalmodel.StateChannelWire `json:"runtimeState"`
	}{&state})
	if err != nil {
		return nil, err
	}
	return h.runtime.NormalizedChannelModelCapabilityRaw(raw)
}
func (h *step17MediaModels) VideoOperations(logicalID, channelID, key string) ([]string, string, error) {
	if h == nil || h.runtime == nil {
		return nil, "", mediaflow.ErrUnavailable
	}
	if logicalID != "" {
		raw, err := h.runtime.RouteCatalogStateRaw()
		if err != nil {
			return nil, "", err
		}
		catalog, err := logicalmodel.DecodeRouteCatalogState(raw)
		if err != nil {
			return nil, "", err
		}
		item, ok := catalog.Models[logicalID]
		if !ok {
			return nil, "", kernel.InvalidModelSelection("指定的逻辑模型不存在")
		}
		return item.ProductSpec.Operations, "", nil
	}
	raw, err := h.CapabilityRaw(channelID, key)
	if err != nil {
		return nil, "", err
	}
	var profile *generation.ModelCapabilityConfig
	if err := json.Unmarshal(raw, &profile); err != nil {
		return nil, "", err
	}
	if profile == nil || profile.Video == nil {
		return nil, "", kernel.ModelCapabilityNotSupported("所选模型与视频生成能力不匹配")
	}
	return profile.Video.Operations, profile.Video.DefaultOperation, nil
}

var _ mediaflow.ModelPort = (*step17MediaModels)(nil)
