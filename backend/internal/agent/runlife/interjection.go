package runlife

import (
	"yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/agent/sessioncontrol"
)

// InterjectionEvent is the owner-side delivery fact; the caller maps it to its
// existing event payload shape.
type InterjectionEvent struct {
	Kind, MessageID, Text, Reason string
	Dropped                       bool
}

// InterjectionApply binds one delivery to the caller's checkpoint state.
type InterjectionApply struct {
	Message         func(content, source string)
	Event           func(InterjectionEvent)
	Recent          func([]string)
	Clear           func()
	ResetCompletion func()
}

// DeliverInterjections consumes the pending queue exactly once. Delivery
// appends canonical messages in order; a drop only records the dropped events.
// Both paths clear the queue and always update the bounded recent-id memory.
func DeliverInterjections(pending []interjection.Item, recent []string, drop bool, reason string, apply InterjectionApply) bool {
	if len(pending) == 0 || apply.Message == nil || apply.Event == nil || apply.Recent == nil || apply.Clear == nil || apply.ResetCompletion == nil {
		return false
	}
	delivery := sessioncontrol.Deliver(pending, recent, drop, reason)
	for index, event := range delivery.Events {
		if !drop {
			message := delivery.Messages[index]
			apply.Message(message.Content, message.Source)
		}
		apply.Event(InterjectionEvent{Kind: event.Kind, MessageID: event.MessageID, Text: event.Text, Reason: event.Reason, Dropped: event.Dropped})
	}
	apply.Recent(delivery.RecentIDs)
	apply.Clear()
	if delivery.ResetCompletion {
		apply.ResetCompletion()
	}
	return true
}
