package logicalmodel

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
)

// Internal state wires are never HTTP response DTOs. Every json:"-" field is explicit.

type logicalRecordWire struct {
	Record             model.LogicalModel
	RevisionSequence   int
	LegacyModelIDsJSON string
	ArchivedAt         *time.Time
}

type revisionWire struct {
	Record                                 model.LogicalModelRevision
	CapabilitySpecJSON, DefaultOptionsJSON string
}

type routedStateWire struct {
	Record    RoutedModel
	Logical   logicalRecordWire
	Revision  revisionWire
	Channel   channelModelWire
	PriceTier *priceTierWire
}

func logicalRecordState(m model.LogicalModel) logicalRecordWire {
	return logicalRecordWire{m, m.RevisionSequence, m.LegacyModelIDsJSON, m.ArchivedAt}
}

func revisionState(m model.LogicalModelRevision) revisionWire {
	return revisionWire{m, m.CapabilitySpecJSON, m.DefaultOptionsJSON}
}

func priceTierState(t model.ChannelModelPriceTier) priceTierWire {
	return priceTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time}
}

func channelModelState(m model.ChannelModel) channelModelWire {
	w := channelModelWire{Record: m, CapabilityJSON: m.CapabilityConfigJSON, Deleted: m.DeletedAt.Valid, DeletedAt: m.DeletedAt.Time}
	if m.PriceTiers != nil {
		w.Tiers = make([]priceTierWire, len(m.PriceTiers))
		for i, t := range m.PriceTiers {
			w.Tiers[i] = priceTierState(t)
		}
	}
	return w
}

func routedState(r *RoutedModel) routedStateWire {
	w := routedStateWire{Record: *r, Logical: logicalRecordState(r.LogicalModel), Revision: revisionState(r.Revision), Channel: channelModelState(r.ChannelModel)}
	if r.PriceTier != nil {
		v := priceTierState(*r.PriceTier)
		w.PriceTier = &v
	}
	return w
}

func routedFromState(w routedStateWire) *RoutedModel {
	r := w.Record
	r.LogicalModel = w.Logical.Record
	r.LogicalModel.RevisionSequence = w.Logical.RevisionSequence
	r.LogicalModel.LegacyModelIDsJSON = w.Logical.LegacyModelIDsJSON
	r.LogicalModel.ArchivedAt = w.Logical.ArchivedAt
	r.Revision = w.Revision.Record
	r.Revision.CapabilitySpecJSON = w.Revision.CapabilitySpecJSON
	r.Revision.DefaultOptionsJSON = w.Revision.DefaultOptionsJSON
	r.ChannelModel = channelModelFromWire(w.Channel)
	if w.PriceTier != nil {
		v := priceTierFromState(*w.PriceTier)
		r.PriceTier = &v
	}
	return &r
}

func priceTierFromState(w priceTierWire) model.ChannelModelPriceTier {
	r := w.Record
	r.SelectorJSON = w.SelectorJSON
	r.CostPricing = w.Cost
	r.DeletedAt.Valid = w.Deleted
	r.DeletedAt.Time = w.DeletedAt
	return r
}

func encodeRoutedState(r *RoutedModel) (json.RawMessage, error) { return json.Marshal(routedState(r)) }

// DecodeRoutedState is deliberately private at the protocol boundary; hosts decode the explicit wire locally.

func decodeRoutedState(raw json.RawMessage) (*RoutedModel, error) {
	var w routedStateWire
	if e := decodeRuntimeJSON(raw, &w); e != nil {
		return nil, e
	}
	return routedFromState(w), nil
}

type catalogStateWire struct {
	Record ModelCatalogResponse
	Hidden [][]catalogModelHidden
}

type catalogModelHidden struct {
	ExplicitChannelLabel string
	CapabilitySpec       json.RawMessage
}

func catalogState(c *ModelCatalogResponse) (json.RawMessage, error) {
	w := catalogStateWire{Record: *c, Hidden: make([][]catalogModelHidden, len(c.Channels))}
	for i, ch := range c.Channels {
		w.Hidden[i] = make([]catalogModelHidden, len(ch.Models))
		for j, m := range ch.Models {
			spec, e := json.Marshal(m.CapabilitySpec)
			if e != nil {
				return nil, e
			}
			w.Hidden[i][j] = catalogModelHidden{m.ExplicitChannelLabel, spec}
		}
	}
	return json.Marshal(w)
}

func (s *Runtime) ModelCatalogStateRaw(a *Access, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var i *Intent
	if len(raw) > 0 {
		v, e := runtimeIntent(raw)
		if e != nil {
			return nil, e
		}
		i = &v
	}
	c, e := s.modelCatalog(a, i)
	if e != nil {
		return nil, e
	}
	return catalogState(c)
}

func (s *Runtime) PublicLogicalModelsStateRaw(a *Access, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var i *Intent
	if len(raw) > 0 {
		v, e := runtimeIntent(raw)
		if e != nil {
			return nil, e
		}
		i = &v
	}
	v, e := s.publicLogicalModels(a, i)
	return runtimeJSON(v, e)
}

func (s *Runtime) ResolveTaskLogicalModelStateRaw(a *Access, id string, raw json.RawMessage, pinned *PinnedRoute) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	i, e := runtimeIntent(raw)
	if e != nil {
		return nil, e
	}
	var r *RoutedModel
	if pinned != nil && pinned.LogicalModelID == id {
		r, e = s.resolvePinnedLogicalModel(a, id, i, *pinned)
	} else {
		r, e = s.resolveLogicalModel(a, id, i)
	}
	if e != nil {
		return nil, e
	}
	return json.Marshal(routedState(r))
}

// ChannelModel JSON fields remain flat for existing Agent readers. Internal state is explicit.

type selectedModelWire struct {
	model.ChannelModel
	RuntimeState *channelModelWire `json:"runtimeState,omitempty"`
}

func selectedModelState(m model.ChannelModel) (json.RawMessage, error) {
	w := channelModelState(m)
	return json.Marshal(selectedModelWire{m, &w})
}

func selectedModelFromState(raw json.RawMessage) (*model.ChannelModel, error) {
	var w selectedModelWire
	if e := decodeRuntimeJSON(raw, &w); e != nil {
		return nil, e
	}
	if w.RuntimeState != nil {
		m := channelModelFromWire(*w.RuntimeState)
		return &m, nil
	}
	return &w.ChannelModel, nil
}

type routeCatalogStateWire struct {
	LoadedAt       time.Time
	CatalogVersion int64
	Models         map[string]catalogLogicalState
	Ordered        []string
}

type catalogLogicalState struct {
	Model       logicalRecordWire
	Revision    revisionWire
	ProductSpec CapabilitySpec
	Defaults    map[string]any
	Routes      []catalogRouteState
}

type catalogRouteState struct {
	Route          model.LogicalModelRoute
	CapabilitySpec CapabilitySpec
	Channel        channelModelWire
}

func (s *Runtime) RouteCatalogStateRaw() (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	c, e := s.routeCatalogSnapshot()
	if e != nil {
		return nil, e
	}
	w := routeCatalogStateWire{LoadedAt: c.LoadedAt, CatalogVersion: c.CatalogVersion, Models: make(map[string]catalogLogicalState, len(c.Models)), Ordered: c.Ordered}
	for id, m := range c.Models {
		v := catalogLogicalState{Model: logicalRecordState(m.Model), Revision: revisionState(m.Revision), ProductSpec: m.ProductSpec, Defaults: m.Defaults}
		for _, r := range m.Routes {
			v.Routes = append(v.Routes, catalogRouteState{r.Route, r.CapabilitySpec, channelModelState(r.ChannelModel)})
		}
		w.Models[id] = v
	}
	return json.Marshal(w)
}
