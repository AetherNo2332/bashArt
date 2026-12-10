package sessioncontrol

import (
	"yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/agent/runtime"
)

const PermissionSource = "permission"
const PermissionHistoryMemory = 32
const Attempts = 4

type DeliveredMessage struct{ Content, Source string }
type DeliveryEvent struct {
	Kind, MessageID, Text, Reason string
	Dropped                       bool
}
type Delivery struct {
	Messages        []DeliveredMessage
	Events          []DeliveryEvent
	RecentIDs       []string
	ResetCompletion bool
}

func InterjectionContent(item interjection.Item) string {
	return interjection.Content(item, item.Source == PermissionSource || item.Source == "generation")
}
func InterjectionSource(item interjection.Item) string {
	return interjection.Source(item, PermissionSource, "generation")
}

// Deliver consumes the pending queue in order. Host application is synchronous
// inside the existing model-step checkpoint; canonical values are never decoded.
func Deliver(pending []interjection.Item, recent []string, drop bool, reason string) Delivery {
	result := Delivery{RecentIDs: recent, ResetCompletion: !drop && len(pending) > 0}
	for _, item := range pending {
		source := InterjectionSource(item)
		if !drop {
			result.Messages = append(result.Messages, DeliveredMessage{Content: InterjectionContent(item), Source: source})
		}
		kind := source + "_delivered"
		if drop {
			kind = source + "_dropped"
		}
		result.Events = append(result.Events, DeliveryEvent{Kind: kind, MessageID: item.ID, Text: item.Text, Reason: reason, Dropped: drop})
		result.RecentIDs = interjection.Remember(result.RecentIDs, item.ID)
	}
	return result
}
func StartPermission(start, current string) string {
	if start != "" {
		return start
	}
	return current
}
func CacheRequest(req runtime.CloudAgentRequest, start string) runtime.CloudAgentRequest {
	req.PermissionMode = StartPermission(start, req.PermissionMode)
	return req
}
func PermissionRequestSeen(changes []PermissionChange, requestID string) bool {
	for _, change := range changes {
		if change.RequestID == requestID {
			return true
		}
	}
	return false
}
func QueuePermissionNotice(pending []interjection.Item, from, to, id string) []interjection.Item {
	return queueNotice(pending, from, to, id)
}
func PermissionLabel(mode string) string { return permissionLabel(mode) }
func ValidPermission(mode string) bool   { return mode == "auto" || mode == "request_approval" }
func StepBudgetExhausted(limits runtime.CallLimits, request runtime.CloudAgentRequest, step int) bool {
	limit := limits.StepLimit(request.Budget.MaxSteps)
	return limit > 0 && step >= limit
}
