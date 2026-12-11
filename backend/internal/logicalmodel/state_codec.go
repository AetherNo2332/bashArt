package logicalmodel

import (
	"encoding/json"
	"errors"

	"yingce/backend/internal/model"
)

// State wire aliases share the model owner's codec; hosts never reconstruct a
// partial persistence row by round-tripping its public JSON projection.
type StateLogicalWire = logicalRecordWire
type StateRevisionWire = revisionWire
type StateRoutedWire = routedStateWire
type StateChannelWire = channelModelWire
type StateTierWire = priceTierWire
type StateGraphWire = graphWire
type CachedLogicalModel = cachedLogicalModel
type CachedLogicalRoute = cachedLogicalRoute
type CatalogSnapshot = routeCatalogSnapshot

var DecodeStateJSON = decodeRuntimeJSON
var DecodeRoutedState = decodeRoutedState
var RoutedFromState = routedFromState
var ChannelModelFromState = channelModelFromWire
var PriceTierFromState = priceTierFromState

// EncodeRoutedState serializes a routed model through the explicit state wire
// so hidden persistence fields survive without the public JSON projection.
func EncodeRoutedState(r *RoutedModel) (json.RawMessage, error) {
	if r == nil {
		return nil, nil
	}
	return encodeRoutedState(r)
}

// EncodeChannelModelState serializes a channel model through the explicit state
// wire so capability, pricing and soft-delete fields survive without the public
// JSON projection.
func EncodeChannelModelState(m model.ChannelModel) (json.RawMessage, error) {
	w := StateChannelWire{Record: m, CapabilityJSON: m.CapabilityConfigJSON, Deleted: m.DeletedAt.Valid, DeletedAt: m.DeletedAt.Time}
	if m.PriceTiers != nil {
		w.Tiers = make([]StateTierWire, len(m.PriceTiers))
		for i, t := range m.PriceTiers {
			w.Tiers[i] = StateTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time}
		}
	}
	return json.Marshal(w)
}

func DecodeCatalogState(raw json.RawMessage) (*ModelCatalogResponse, error) {
	var wire catalogStateWire
	if err := decodeRuntimeJSON(raw, &wire); err != nil {
		return nil, err
	}
	if len(wire.Hidden) != len(wire.Record.Channels) {
		return nil, errors.New("catalog state channel length mismatch")
	}
	for i := range wire.Record.Channels {
		if len(wire.Hidden[i]) != len(wire.Record.Channels[i].Models) {
			return nil, errors.New("catalog state model length mismatch")
		}
		for j, hidden := range wire.Hidden[i] {
			item := &wire.Record.Channels[i].Models[j]
			item.ExplicitChannelLabel = hidden.ExplicitChannelLabel
			if err := decodeRuntimeJSON(hidden.CapabilitySpec, &item.CapabilitySpec); err != nil {
				return nil, err
			}
		}
	}
	return &wire.Record, nil
}

func DecodeRouteCatalogState(raw json.RawMessage) (*CatalogSnapshot, error) {
	var wire routeCatalogStateWire
	if err := decodeRuntimeJSON(raw, &wire); err != nil {
		return nil, err
	}
	out := &routeCatalogSnapshot{LoadedAt: wire.LoadedAt, CatalogVersion: wire.CatalogVersion, Ordered: wire.Ordered, Models: make(map[string]cachedLogicalModel, len(wire.Models))}
	for id, state := range wire.Models {
		restored := routedFromState(routedStateWire{Logical: state.Model, Revision: state.Revision})
		item := cachedLogicalModel{Model: restored.LogicalModel, Revision: restored.Revision, ProductSpec: state.ProductSpec, Defaults: state.Defaults}
		for _, route := range state.Routes {
			item.Routes = append(item.Routes, cachedLogicalRoute{Route: route.Route, CapabilitySpec: route.CapabilitySpec, ChannelModel: channelModelFromWire(route.Channel)})
		}
		out.Models[id] = item
	}
	return out, nil
}
