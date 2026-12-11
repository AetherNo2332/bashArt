// Package lifecycle adapts the composition capability set to the task retry
// and cancel host ports. Each dependency is an explicit function value so the
// capability package never imports the bootstrap Host, repository or platform
// configuration type.
package lifecycle

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	workflowtools "yingce/backend/internal/tools/workflow"
)

// RetryOptions is the retry-flow capability set. Billing and feature checks
// stay in the composition root; this adapter owns only wire adaptation and the
// exact Task retry host protocol.
type RetryOptions struct {
	Draining              func() bool
	DecryptInput          func(string) (string, error)
	RequireTaskFeatures   func(userID, projectID, taskType, operation, workbenchKind string, raw json.RawMessage) error
	PrepareLogicalRetry   func(*model.Task, json.RawMessage) (json.RawMessage, error)
	RequireCustomChannels func() error
	RetryBillingOrder     func(string, *model.Task, json.RawMessage) (*model.BillingOrder, error)
	ApplyRetryCap         func(string, *model.Task, *model.BillingOrder) error
	ActiveTaskLimit       func() (int, error)
	EnsureProjectActive   func(string, string) error
	CheckRetryEligibility func(string) error
	Log                   func(string, string, string, string, string) error
}

type retryHost struct{ options RetryOptions }

var _ taskmod.RetryHost = retryHost{}

// NewRetryHost adapts the retry capability set to the Task retry host contract.
func NewRetryHost(o RetryOptions) taskmod.RetryHost {
	return retryHost{options: o}
}

func (h retryHost) Draining() bool { return h.options.Draining() }
func (h retryHost) DecryptInput(raw string) (string, error) {
	return h.options.DecryptInput(raw)
}
func (h retryHost) RequireTaskFeatures(u, p, t, o, w string, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	return h.options.RequireTaskFeatures(u, p, t, o, w, raw)
}
func (h retryHost) PrepareLogicalRetry(t *model.Task, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	raw, retryErr := h.options.PrepareLogicalRetry(t, raw)
	if len(raw) > 0 {
		var next map[string]any
		if e := logicalmodel.DecodeStateJSON(raw, &next); e != nil {
			return e
		}
		clear(input)
		for k, v := range next {
			input[k] = v
		}
	}
	return retryErr
}
func (h retryHost) RequireCustomChannels(input map[string]any) error {
	config, _ := input["config"].(map[string]any)
	channel, _ := config["channelId"].(string)
	base, _ := config["baseUrl"].(string)
	key, _ := config["apiKey"].(string)
	protocolID, _ := config["interfaceType"].(string)
	if workflowtools.IsRunningHubInterface(protocolID) || channel != "" || generation.SystemChannelIDFromBaseURL(base) != "" || base == "" || key == "" {
		return nil
	}
	return h.options.RequireCustomChannels()
}
func (h retryHost) CappedRetryBillingOrder(user string, t *model.Task, input map[string]any) (*model.BillingOrder, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return nil, e
	}
	order, e := h.options.RetryBillingOrder(user, t, raw)
	if e != nil {
		return nil, e
	}
	return order, h.options.ApplyRetryCap(user, t, order)
}
func (h retryHost) ActiveTaskLimit() (int, error) { return h.options.ActiveTaskLimit() }
func (h retryHost) EnsureProjectActive(u, p string) error {
	return h.options.EnsureProjectActive(u, p)
}
func (h retryHost) CheckRetryEligibility(id string) error {
	return h.options.CheckRetryEligibility(id)
}
func (h retryHost) Log(u, t, l, m, p string) error { return h.options.Log(u, t, l, m, p) }

// CancelOptions is the cancel-flow capability set. All methods must stay
// idempotent because cancellation settles after the database terminal state.
type CancelOptions struct {
	CancelActiveTask            func(string)
	Replay                      func() *taskapp.ReplayService
	Log                         func(string, string, string, string, string) error
	RunTask                     func(func()) bool
	RequestProviderCancellation func(context.Context, *model.Task) error
	RefundBilling               func(string, string) error
	MarkBillingUncertain        func(string, string) error
}

type cancelHost struct{ options CancelOptions }

var _ taskmod.CancelHost = cancelHost{}

// NewCancelHost adapts the cancel capability set to the Task cancel host contract.
func NewCancelHost(o CancelOptions) taskmod.CancelHost {
	return cancelHost{options: o}
}

func (h cancelHost) CancelActiveTask(id string) { h.options.CancelActiveTask(id) }
func (h cancelHost) FinalizeTextReplay(id string, status model.TaskStatus) error {
	if h.options.Replay == nil || h.options.Replay() == nil {
		return taskapp.ErrReplayUnavailable
	}
	return h.options.Replay().FinalizeTaskTextReplay(id, status)
}
func (h cancelHost) Log(u, t, l, m, p string) error { return h.options.Log(u, t, l, m, p) }
func (h cancelHost) RunWorkerTask(run func()) bool  { return h.options.RunTask(run) }
func (h cancelHost) RequestProviderCancellation(ctx context.Context, t *model.Task) error {
	return h.options.RequestProviderCancellation(ctx, t)
}
func (h cancelHost) RefundBilling(id, reason string) error {
	return h.options.RefundBilling(id, reason)
}
func (h cancelHost) MarkBillingUncertain(id, reason string) error {
	return h.options.MarkBillingUncertain(id, reason)
}
