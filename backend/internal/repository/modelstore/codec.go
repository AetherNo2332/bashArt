package modelstore

import (
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The state wires come from logicalmodel so the runtime and the store share one
// explicit persistence contract; these helpers only fill and frame them.

func channelState(r model.ChannelModel) logicalmodel.StateChannelWire {
	w := logicalmodel.StateChannelWire{Record: r, CapabilityJSON: r.CapabilityConfigJSON, Deleted: r.DeletedAt.Valid, DeletedAt: r.DeletedAt.Time}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, logicalmodel.StateTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time})
	}
	return w
}

func marshalChannelModel(r *model.ChannelModel) (json.RawMessage, error) {
	if r == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(channelState(*r))
}

func marshalChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	wire := make([]logicalmodel.StateChannelWire, 0, len(rows))
	for _, r := range rows {
		wire = append(wire, channelState(r))
	}
	return json.Marshal(wire)
}

func marshalGraphs(rows map[string]*repository.LogicalModelGraph) (json.RawMessage, error) {
	wire := make(map[string]*logicalmodel.StateGraphWire, len(rows))
	for id, g := range rows {
		if g == nil {
			continue
		}
		w := &logicalmodel.StateGraphWire{Revision: g.Revision, Routes: g.Routes}
		if g.Revision != nil {
			w.RevisionState = &logicalmodel.StateRevisionWire{Record: *g.Revision, CapabilitySpecJSON: g.Revision.CapabilitySpecJSON, DefaultOptionsJSON: g.Revision.DefaultOptionsJSON}
		}
		for _, r := range g.ChannelModels {
			w.Models = append(w.Models, channelState(r))
		}
		wire[id] = w
	}
	return json.Marshal(wire)
}
