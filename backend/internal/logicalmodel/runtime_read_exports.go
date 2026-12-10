package logicalmodel

import (
	"encoding/json"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// PrepareChannelModelQuoteRaw keeps the resolved intent and quote together. The
// host decodes a private view; Intent's dynamic options never cross a typed port.
func (s *Runtime) PrepareChannelModelQuoteRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	var req ChannelModelQuoteRequest
	if err := decodeRuntimeJSON(raw, &req); err != nil {
		return nil, err
	}
	prepared, err := s.prepareChannelModelQuote(userID, req)
	return runtimeJSON(prepared, err)
}

// PublicSystemChannelCatalogStateRaw projects the channel-only catalog without
// the historical availability query performed by ModelCatalogStateRaw. The
// state envelope preserves CapabilitySpec and ExplicitChannelLabel (json:"-").
func (s *Runtime) PublicSystemChannelCatalogStateRaw(access *Access, raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	var intent *Intent
	if len(raw) > 0 {
		if err := decodeRuntimeJSON(raw, &intent); err != nil {
			return nil, err
		}
	}
	channels, err := s.publicSystemChannelCatalog(access, intent)
	if err != nil {
		return nil, err
	}
	return catalogState(&ModelCatalogResponse{Source: ModelCatalogSourceSystem, Models: []json.RawMessage{}, Channels: channels})
}

// SanitizeChannelModelStateRaw uses the same projection as the catalog without
// applying a user's pricing multiplier. The supplied model uses the complete
// channel state envelope, so persisted capability and tier selectors survive.
func (s *Runtime) SanitizeChannelModelStateRaw(raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	cm, err := decodeChannelModel(raw)
	if err != nil {
		return nil, err
	}
	item, err := s.sanitizeChannelModel(cm)
	if err != nil {
		return nil, err
	}
	return catalogState(&ModelCatalogResponse{Channels: []PublicChannelCatalog{{Models: []PublicChannelModel{item}}}})
}

func (s *Runtime) ChannelModelMatchesIntentRaw(raw, intentRaw json.RawMessage) (bool, error) {
	if err := s.Ready(); err != nil {
		return false, err
	}
	cm, err := decodeChannelModel(raw)
	if err != nil {
		return false, err
	}
	var intent *Intent
	if err := decodeRuntimeJSON(intentRaw, &intent); err != nil {
		return false, err
	}
	return s.channelModelMatchesIntent(cm, intent)
}

func (s *Runtime) ChannelModelPriceTierForBillingRaw(raw json.RawMessage, tierID, capability string, intentRaw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	cm, err := decodeChannelModel(raw)
	if err != nil {
		return nil, err
	}
	if cm == nil {
		return nil, ErrNotFound
	}
	intent, err := runtimeIntent(intentRaw)
	if err != nil {
		return nil, err
	}
	tier, err := s.channelModelPriceTierForBilling(*cm, tierID, capability, intent)
	if err != nil {
		return nil, err
	}
	if tier == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(priceTierState(*tier))
}

// PrepareLogicalModelBundleStateRaw validates a bundle without saving it. IDs
// are allocated by the existing domain service after request validation.
func (s *Runtime) PrepareLogicalModelBundleStateRaw(actorID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if actorID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	var req LogicalModelRequest
	if err := decodeRuntimeJSON(raw, &req); err != nil {
		return nil, err
	}
	bundle, err := s.domainService().PrepareBundle(actorID, id, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Item     logicalRecordWire
		Revision revisionWire
		Routes   []model.LogicalModelRoute
		Creating bool
	}{logicalRecordState(*bundle.Item), revisionState(*bundle.Revision), bundle.Routes, bundle.Creating})
}
