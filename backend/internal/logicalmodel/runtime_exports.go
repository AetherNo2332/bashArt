package logicalmodel

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func runtimeJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func runtimeIntent(raw json.RawMessage) (Intent, error) {
	var i Intent
	if len(raw) == 0 {
		return i, nil
	}
	err := decodeRuntimeJSON(raw, &i)
	return i, err
}

func (s *Runtime) RequireChannelForUser(userID, channelID string) error {
	if err := s.Ready(); err != nil {
		return err
	}
	a, err := s.deps.UserAccess(userID)
	if err != nil {
		return err
	}
	return a.requireChannel(channelID)
}

// ResolveLogicalModelRaw preserves the existing Agent contract: only the selected channel model is returned.

func (s *Runtime) ResolveLogicalModelRaw(userID, logicalID string, raw json.RawMessage) (json.RawMessage, error) {

	if err := s.Ready(); err != nil {
		return nil, err
	}
	i, err := runtimeIntent(raw)
	if err != nil {
		return nil, err
	}
	a, err := s.deps.UserAccess(userID)
	if err != nil {
		return nil, err
	}
	r, err := s.resolveLogicalModel(a, logicalID, i)
	if err != nil {
		return nil, err
	}
	return selectedModelState(r.ChannelModel)

}

// ResolveTaskLogicalModelRaw returns the full route selection for creation preparation.

func (s *Runtime) ResolveTaskLogicalModelRaw(userID, logicalID string, raw json.RawMessage, pinned *PinnedRoute) (json.RawMessage, error) {

	if err := s.Ready(); err != nil {
		return nil, err
	}
	i, err := runtimeIntent(raw)
	if err != nil {
		return nil, err
	}
	a, err := s.deps.UserAccess(userID)
	if err != nil {
		return nil, err
	}

	var r *RoutedModel

	if pinned != nil && pinned.LogicalModelID == logicalID {
		r, err = s.resolvePinnedLogicalModel(a, logicalID, i, *pinned)
	} else {
		r, err = s.resolveLogicalModel(a, logicalID, i)
	}

	if err != nil {
		return nil, err
	}
	return encodeRoutedState(r)

}

func (s *Runtime) NormalizedChannelModelCapabilityRaw(raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	m, err := selectedModelFromState(raw)
	if err != nil {
		return nil, err
	}
	v, e := s.normalizedChannelModelCapability(m)
	return runtimeJSON(v, e)
}

func (s *Runtime) ValidateTaskCapabilityRaw(raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return raw, err
	}
	return s.taskValidator().ValidateTaskCapability(raw)
}

func (s *Runtime) ModelCatalogForUserRaw(user *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if user == nil {
		return nil, ErrRuntimeUnavailable
	}
	if err := s.Ready(); err != nil {
		return nil, err
	}
	a, e := s.deps.UserAccess(user.ID)
	if e != nil {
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
	v, e := s.modelCatalog(a, i)
	return runtimeJSON(v, e)
}

func (s *Runtime) PublicLogicalModelsForUserRaw(user *model.User, raw json.RawMessage) (json.RawMessage, error) {
	if user == nil {
		return nil, ErrRuntimeUnavailable
	}
	if err := s.Ready(); err != nil {
		return nil, err
	}
	a, e := s.deps.UserAccess(user.ID)
	if e != nil {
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

func (s *Runtime) PublicSystemLogicalModelsRaw() (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	v, e := s.publicSystemLogicalModels()
	return runtimeJSON(v, e)
}

func (s *Runtime) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var req ChannelModelQuoteRequest
	if e := decodeRuntimeJSON(raw, &req); e != nil {
		return nil, e
	}
	v, e := s.quoteChannelModel(userID, req)
	return runtimeJSON(v, e)
}

func (s *Runtime) QuoteLogicalModelRaw(userID, logicalID string, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	i, e := runtimeIntent(raw)
	if e != nil {
		return nil, e
	}
	v, e := s.quoteLogicalModel(userID, logicalID, i)
	return runtimeJSON(v, e)
}

func (s *Runtime) AdminLogicalModelsRaw(actor *model.User) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	v, e := s.adminLogicalModels(actor)
	return runtimeJSON(v, e)
}

func (s *Runtime) SaveAdminLogicalModelRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var req LogicalModelRequest
	if e := decodeRuntimeJSON(raw, &req); e != nil {
		return nil, e
	}
	v, e := s.saveAdminLogicalModel(actor, id, req)
	return runtimeJSON(v, e)
}

func (s *Runtime) DeleteAdminLogicalModel(actor *model.User, id string) error {
	if e := s.Ready(); e != nil {
		return e
	}
	return s.deleteAdminLogicalModel(actor, id)
}

func (s *Runtime) SimulateLogicalModelRouteRaw(actor *model.User, id string, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	i, e := runtimeIntent(raw)
	if e != nil {
		return nil, e
	}
	v, e := s.simulateLogicalModelRoute(actor, id, i)
	return runtimeJSON(v, e)
}

func (s *Runtime) EcommerceChannelModelMatchesIntent(id string, vision bool) (bool, error) {
	if e := s.Ready(); e != nil {
		return false, e
	}
	return s.ecommerceChannelModelMatchesIntent(id, vision)
}

func PinnedRouteFromPreparedTask(task *model.Task, order *model.BillingOrder) *PinnedRoute {
	return pinnedRouteFromPreparedTask(task, order)
}

func (s *Runtime) SaveAdminLogicalModelStateRaw(actor *model.User, id string, raw json.RawMessage, sourceID string) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var req LogicalModelRequest
	if e := decodeRuntimeJSON(raw, &req); e != nil {
		return nil, e
	}
	req.SourceChannelModelID = sourceID
	v, e := s.saveAdminLogicalModel(actor, id, req)
	return runtimeJSON(v, e)
}

// PreparedChannelModelQuote is the host-facing result of admission and pricing.
type PreparedChannelModelQuote struct {
	Intent Intent
	Quote  *LogicalModelQuote
}

func (s *Runtime) PrepareChannelModelQuote(userID string, req ChannelModelQuoteRequest) (*PreparedChannelModelQuote, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	v, e := s.prepareChannelModelQuote(userID, req)
	if e != nil {
		return nil, e
	}
	return &PreparedChannelModelQuote{Intent: v.Intent, Quote: v.Quote}, nil
}
