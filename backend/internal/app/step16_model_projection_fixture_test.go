package app

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/providercatalog"
	taskapp "yingce/backend/internal/task/application"
)

type ModelRequestIntent = logicalmodel.Intent
type PublicLogicalModel = logicalmodel.PublicLogicalModel
type ModelCatalogResponse = providercatalog.ModelCatalogResponse
type CapabilitySpec = generation.CapabilitySpec
type ChannelModelQuoteRequest = logicalmodel.ChannelModelQuoteRequest
type LogicalModelQuote = logicalmodel.LogicalModelQuote
type QuoteReferenceVideo = logicalmodel.QuoteReferenceVideo
type RoutedModel = logicalmodel.RoutedModel
type VideoTokenEstimate = logicalmodel.VideoTokenEstimate
type PublicLogicalModelPriceTier = logicalmodel.PublicLogicalModelPriceTier
type OutboundHeader = outbound.OutboundHeader

func taskBillingOrderForTest(t *testing.T, svc *Service, user string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return svc.ModelRuntime.TaskBillingOrderRaw(user, task, raw)
}

func newBillingOrderForTest(t *testing.T, svc *Service, user, task, key, channel, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate) (*model.BillingOrder, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	return svc.ModelRuntime.NewBillingOrder(user, task, key, channel, modelKey, capability, scene, quantity, estimate)
}

func newBillingOrderWithPriceTierForTest(t *testing.T, svc *Service, user, task, key, channel, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate, tier string, intents ...logicalmodel.Intent) (*model.BillingOrder, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	// Preserve absent intent and function-bearing reference media estimates.
	var raw json.RawMessage
	if len(intents) > 0 {
		var err error
		raw, err = json.Marshal(intents[0])
		if err != nil {
			return nil, err
		}
	}
	return svc.ModelRuntime.NewBillingOrderWithPriceTierRaw(user, task, key, channel, modelKey, capability, scene, quantity, estimate, tier, raw)
}

func publicSystemChannelCatalogForTest(t *testing.T, svc *Service, access *logicalmodel.Access, intent *logicalmodel.Intent) ([]providercatalog.PublicChannelCatalog, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	var raw json.RawMessage
	var err error
	if intent != nil {
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
	}
	raw, err = svc.ModelRuntime.PublicSystemChannelCatalogStateRaw(access, raw)
	if err != nil {
		return nil, err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return nil, err
	}
	return catalog.Channels, nil
}

// Return canonical input even on validation failure: callers inspect rewrites
// made before a later field is rejected by the real capability validator.
func validateModelCapabilityForTest(t *testing.T, svc *Service, input map[string]any) error {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	next, validationErr := svc.ModelRuntime.ValidateTaskCapabilityRaw(raw)
	if len(next) > 0 {
		var canonical map[string]any
		if err := logicalmodel.DecodeStateJSON(next, &canonical); err != nil {
			return err
		}
		clear(input)
		for key, value := range canonical {
			input[key] = value
		}
	}
	return validationErr
}

func quoteLogicalModelForTest(t *testing.T, svc *Service, user, id string, intent logicalmodel.Intent) (*logicalmodel.LogicalModelQuote, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = svc.ModelRuntime.QuoteLogicalModelRaw(user, id, raw)
	if err != nil {
		return nil, err
	}
	var quote logicalmodel.LogicalModelQuote
	if err := logicalmodel.DecodeStateJSON(raw, &quote); err != nil {
		return nil, err
	}
	return &quote, nil
}

func resolveLogicalModelForTest(t *testing.T, svc *Service, access *logicalmodel.Access, id string, intent logicalmodel.Intent) (*logicalmodel.RoutedModel, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	if access == nil {
		access = testGroupAccess(svc)
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = svc.ModelRuntime.ResolveTaskLogicalModelStateRaw(access, id, raw, nil)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRoutedState(raw)
}

func prepareChannelModelQuoteForTest(t *testing.T, svc *Service, user string, req logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.PreparedChannelModelQuote, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	raw, err = svc.ModelRuntime.PrepareChannelModelQuoteRaw(user, raw)
	if err != nil {
		return nil, err
	}
	var prepared logicalmodel.PreparedChannelModelQuote
	if err := logicalmodel.DecodeStateJSON(raw, &prepared); err != nil {
		return nil, err
	}
	return &prepared, nil
}

// Test-only projections call real owners; no copied admission/catalog rules.
func (s *Service) ModelCatalog(access *logicalmodel.Access, intent *logicalmodel.Intent) (*providercatalog.ModelCatalogResponse, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	var raw json.RawMessage
	var err error
	if intent != nil {
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
	}
	raw, err = s.ModelRuntime.ModelCatalogStateRaw(access, raw)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeCatalogState(raw)
}
func (s *Service) ModelCatalogForUser(user *model.User, intent *logicalmodel.Intent) (*providercatalog.ModelCatalogResponse, error) {
	if s == nil || s.ModelRuntime == nil || user == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	access, err := s.ModelUserAccess(user.ID)
	if err != nil {
		return nil, err
	}
	return s.ModelCatalog(access, intent)
}
func (s *Service) PublicLogicalModelsForUser(user *model.User, intent *logicalmodel.Intent) ([]logicalmodel.PublicLogicalModel, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	var raw json.RawMessage
	var err error
	if intent != nil {
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
	}
	raw, err = s.ModelRuntime.PublicLogicalModelsForUserRaw(user, raw)
	if err != nil {
		return nil, err
	}
	var values []logicalmodel.PublicLogicalModel
	err = logicalmodel.DecodeStateJSON(raw, &values)
	return values, err
}
func (s *Service) QuoteChannelModel(user string, req logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.LogicalModelQuote, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	raw, err = s.ModelRuntime.QuoteChannelModelRaw(user, raw)
	if err != nil {
		return nil, err
	}
	var value logicalmodel.LogicalModelQuote
	if err := logicalmodel.DecodeStateJSON(raw, &value); err != nil {
		return nil, err
	}
	return &value, nil
}
func (s *Service) resolveSystemChannelModelSelection(access *logicalmodel.Access, input map[string]any, kind, operation string) (map[string]any, error) {
	if s == nil || s.TaskApplication == nil {
		return input, taskapp.ErrUnavailable
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return input, err
	}
	raw, err = s.TaskApplication.SystemChannelSelectionRaw(access, raw, kind, operation)
	if len(raw) > 0 {
		var next map[string]any
		if decodeErr := logicalmodel.DecodeStateJSON(raw, &next); decodeErr != nil {
			return input, decodeErr
		}
		clear(input)
		for k, v := range next {
			input[k] = v
		}
	}
	return input, err
}
