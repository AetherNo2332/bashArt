package internal

import (
	"strings"
	"time"

	auditmodel "bashart/backend/foundation/audit"
)

// Administrator write audit vocabulary. The action names follow the billing.*
// convention and are the only place these strings exist: the surface never
// spells an audit action, and a reviewer can list every governance write of
// the capability from this block.
const (
	// ActionAdminReconciliationRun records a manually triggered reconciliation
	// of one business day.
	ActionAdminReconciliationRun = "payment.admin_reconciliation_run"
	// ActionAdminOrderQuery records an administrator query that changed the
	// order state (paid or closed). A no-op query writes nothing.
	ActionAdminOrderQuery = "payment.admin_order_query"
	// ActionAdminOrderClose records an administrator close that changed the
	// order state (credited or closed). A no-op close writes nothing.
	ActionAdminOrderClose = "payment.admin_order_close"
)

// Audit target types of the two payment governance objects.
const (
	TargetTypeReconciliationRun = "payment_reconciliation_run"
	TargetTypeOrder             = "payment_order"
)

// ValidateActor normalizes the administrator actor resolved by the surface and
// refuses an empty one. The actor may only come from the live session: the
// surface re-validates here so a future surface that forgets the gate cannot
// write an unaudited or anonymously attributed state change.
func ValidateActor(actorUserID string) (string, error) {
	actor := strings.TrimSpace(actorUserID)
	if actor == "" {
		return "", Invalid("payment: an administrator actor is required for an administrator write")
	}
	return actor, nil
}

// AuditEntry builds one governance entry for an administrator write. RequestID
// and TraceID share one freshly minted identity so a caller that has no
// request correlation still leaves a traceable row; the entry id itself is
// minted by the audit journal. CreatedAt is the capability clock, so a pinned
// test clock produces a byte-identical row.
func AuditEntry(actor, action, targetType, targetID, summary string, metadata map[string]string,
	now time.Time, newID func() (string, error)) (auditmodel.Entry, error) {
	requestID, err := newID()
	if err != nil {
		return auditmodel.Entry{}, err
	}
	return auditmodel.Entry{
		ActorUserID: actor,
		Action:      action,
		TargetType:  targetType,
		TargetID:    strings.TrimSpace(targetID),
		Summary:     summary,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata:    metadata,
		CreatedAt:   now.UTC(),
	}, nil
}

// StatusMetadata renders the from/to/provider facts of an order state change.
// Only non-empty values are written, so an audit row never carries a key with
// an empty value that would read like a fact.
func StatusMetadata(fromStatus, toStatus, provider string, extra map[string]string) map[string]string {
	metadata := map[string]string{
		"from_status": strings.TrimSpace(fromStatus),
		"to_status":   strings.TrimSpace(toStatus),
		"provider":    strings.TrimSpace(provider),
	}
	for key, value := range extra {
		if strings.TrimSpace(value) != "" {
			metadata[key] = strings.TrimSpace(value)
		}
	}
	return metadata
}
