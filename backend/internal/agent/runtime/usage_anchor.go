package runtime

import "reflect"

// UsagePort is read-only. The host keeps ownership checks and transaction scope.
type UsagePort interface {
	TaskRoute(taskID string) (model, channel string, available bool)
	TaskUsage(taskID string) (UsageFact, bool)
}
type UsageFact struct {
	Model, ChannelID                        string
	InputTokens, CachedTokens, OutputTokens int64
}
type UsageRequest struct {
	TaskID, Operation                                string
	Step, EstimatedTokens, SourceBytes, WindowTokens int
	Signature, Model, ChannelID                      string
	Selection                                        ModelSelection
	Anchor                                           *TokenAnchor
}
type UsageDecision struct {
	Model, ChannelID string
	Anchor           *TokenAnchor
	Transition       AnchorTransition
	HasTransition    bool
	Recorded         bool
}

func missingUsagePort(port UsagePort) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Chan, reflect.Slice:
		return value.IsNil()
	}
	return false
}
func usageRoute(port UsagePort, request UsageRequest) UsageDecision {
	decision := UsageDecision{Model: request.Model, ChannelID: request.ChannelID, Anchor: request.Anchor}
	if missingUsagePort(port) || request.TaskID == "" || request.Operation != StepOperation {
		return decision
	}
	if model, channel, ok := port.TaskRoute(request.TaskID); ok {
		if model != "" {
			decision.Model = model
		}
		if channel != "" {
			decision.ChannelID = channel
		}
	}
	return decision
}
func usageExpiryRoute(request UsageRequest, decision UsageDecision) (string, string) {
	model, channel := decision.Model, decision.ChannelID
	if model == "" && channel == "" {
		model = request.Selection.ChannelModelKey
		if model == "" {
			model = request.Selection.Model
		}
		channel = request.Selection.ChannelID
		if request.Selection.LogicalModelID != "" || channel == "" {
			if request.Anchor != nil {
				model, channel = request.Anchor.Model, request.Anchor.ChannelID
			}
		}
	} else {
		if model == "" {
			model = request.Selection.Model
		}
		if channel == "" {
			channel = request.Selection.ChannelID
		}
	}
	return model, channel
}
func UsageAnchor(port UsagePort, request UsageRequest) UsageDecision {
	decision := usageRoute(port, request)
	model, channel := usageExpiryRoute(request, decision)
	decision.Transition, decision.HasTransition = ExpireTokenAnchor(decision.Anchor, model, channel)
	if missingUsagePort(port) || request.TaskID == "" || request.Operation != StepOperation {
		return decision
	}
	if decision.Anchor != nil && decision.Anchor.TaskID == request.TaskID {
		return decision
	}
	usage, ok := port.TaskUsage(request.TaskID)
	if !ok {
		return decision
	}
	if usage.Model != "" {
		decision.Model = usage.Model
	}
	if usage.ChannelID != "" {
		decision.ChannelID = usage.ChannelID
	}
	decision.Anchor = &TokenAnchor{TaskID: request.TaskID, Step: request.Step, InputTokens: usage.InputTokens, CachedTokens: usage.CachedTokens, OutputTokens: usage.OutputTokens, EstimatedTokens: request.EstimatedTokens, SourceBytes: request.SourceBytes, Signature: request.Signature, Model: decision.Model, ChannelID: decision.ChannelID, ContextWindowTokens: request.WindowTokens, Accepted: true}
	decision.Recorded = true
	return decision
}
