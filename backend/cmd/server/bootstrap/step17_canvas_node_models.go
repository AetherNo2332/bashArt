package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func step17CanvasSelectionAccess(value *canvasruntime.SelectionAdmission) *logicalmodel.Access {
	if value == nil {
		return nil
	}
	snapshot := modelaccess.SelectionSnapshotAccess(value.UserID, value.Group, value.Admin, value.ChannelIDs)
	return &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
}
func step17CanvasNormalizedCapability(runtime *logicalmodel.Runtime, item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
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
