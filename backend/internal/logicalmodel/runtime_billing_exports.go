package logicalmodel

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

func (s *Runtime) TaskBillingOrderRaw(userID string, t *model.Task, raw json.RawMessage) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	var input map[string]any
	if e := decodeRuntimeJSON(raw, &input); e != nil {
		return nil, e
	}
	return s.taskBillingOrder(userID, t, input)
}

func (s *Runtime) NewBillingOrder(userID, taskID, key, channelID, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.newBillingOrder(userID, taskID, key, channelID, modelKey, capability, scene, quantity, estimate)
}

func (s *Runtime) NewBillingOrderWithPriceTierRaw(userID, taskID, key, channelID, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate, tierID string, raw json.RawMessage) (*model.BillingOrder, error) {
	return s.NewBillingOrderWithPriceTierAtRaw(time.Now(), userID, taskID, key, channelID, modelKey, capability, scene, quantity, estimate, tierID, raw)
}

func (s *Runtime) NewBillingOrderWithPriceTierAtRaw(at time.Time, userID, taskID, key, channelID, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate, tierID string, raw json.RawMessage) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	if len(raw) == 0 {
		return s.newBillingOrderWithPriceTierAt(at, userID, taskID, key, channelID, modelKey, capability, scene, quantity, estimate, tierID)
	}
	i, e := runtimeIntent(raw)
	if e != nil {
		return nil, e
	}
	return s.newBillingOrderWithPriceTierAt(at, userID, taskID, key, channelID, modelKey, capability, scene, quantity, estimate, tierID, i)
}

func (s *Runtime) ReserveProxyBilling(userID, channelID, modelKey, capability, scene, key string, quantity int64) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.reserveProxyBilling(userID, channelID, modelKey, capability, scene, key, quantity)
}

func (s *Runtime) ReserveProxyBillingWithBody(userID, channelID, modelKey, capability, scene, key string, quantity int64, body []byte) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.reserveProxyBillingWithBody(userID, channelID, modelKey, capability, scene, key, quantity, body)
}

func (s *Runtime) NewEcommerceBillingDraft(userID, runID, key, channelID, modelKey string) (*model.BillingOrder, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.newEcommerceBillingDraft(userID, runID, key, channelID, modelKey)
}

func (s *Runtime) BeginTaskRouteAttempt(task *model.Task) (*model.RouteAttempt, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.beginTaskRouteAttempt(task)
}

func (s *Runtime) MarkRouteAttemptDispatching(a *model.RouteAttempt) error {
	if e := s.Ready(); e != nil {
		return e
	}
	return s.markRouteAttemptDispatching(a)
}

func (s *Runtime) NextRouteAttemptAfterFailure(t *model.Task, a *model.RouteAttempt, err error) (*model.RouteAttempt, error) {
	if e := s.Ready(); e != nil {
		return nil, e
	}
	return s.nextRouteAttemptAfterFailure(t, a, err)
}

func (s *Runtime) FinishTaskRouteAttempt(a *model.RouteAttempt, t *model.Task, err error) {
	if s == nil {
		return
	}
	s.finishTaskRouteAttempt(a, t, err)
}

func (s *Runtime) PrepareLogicalTaskRetryRaw(task *model.Task, raw json.RawMessage) (json.RawMessage, error) {
	if e := s.Ready(); e != nil {
		return raw, e
	}
	var input map[string]any
	if e := decodeRuntimeJSON(raw, &input); e != nil {
		return raw, e
	}
	err := s.prepareLogicalTaskRetry(task, input)
	encoded, e := json.Marshal(input)
	if e != nil {
		return raw, e
	}
	return encoded, err
}

// ApplyRoutedProviderSelectionRaw lets task admission consume the same projection as retry routing.

func ApplyRoutedProviderSelectionRaw(raw, selection json.RawMessage) (json.RawMessage, error) {
	var input map[string]any
	var r *RoutedModel
	if e := decodeRuntimeJSON(raw, &input); e != nil {
		return raw, e
	}
	var e error
	r, e = decodeRoutedState(selection)
	if e != nil {
		return raw, e
	}
	return json.Marshal(applyRuntimeProviderSelection(input, r))
}
