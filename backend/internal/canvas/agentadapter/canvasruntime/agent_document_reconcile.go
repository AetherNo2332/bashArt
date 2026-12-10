package canvasruntime

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/kernel"
)

// PrepareAgentDocumentRaw preserves reference-field reconciliation and the 8 MiB cap.
// Resource ownership and quota are enforced by the transaction host after this step.
func PrepareAgentDocumentRaw(before, desired json.RawMessage, now time.Time) (json.RawMessage, error) {
	doc, err := canvasRuleObject(desired)
	if err != nil {
		return nil, err
	}
	previous, err := canvasRuleObject(before)
	if err != nil {
		return nil, err
	}
	if references.Enabled(doc) {
		result, err := references.Reconcile(previous, doc, capability.BuiltinRegistry(), func() string { return "ref-" + kernel.NewID() })
		if err != nil {
			if typed, ok := err.(*references.Error); ok {
				return nil, cloudAgentFieldError(typed.Field, typed.Reason, typed.Message)
			}
			return nil, err
		}
		doc = result.Document
	}
	doc["updatedAt"] = now.UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if len(raw) > 8<<20 {
		return nil, kernel.BadAuthRequest("画布大小超限")
	}
	return raw, nil
}
