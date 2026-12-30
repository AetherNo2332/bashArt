// Package internal holds the refund axis rules: the reversal lifecycle guard,
// the product-kind branch and the audit vocabulary. Pure functions, no port.
package internal

import (
	"strings"
	"time"

	auditmodel "bashart/backend/foundation/audit"
)

// StatusPaid is the checkout lifecycle state a refund starts from. The other
// checkout statuses (pending/closed/failed) refuse a refund; the refunding and
// refunded terminal states are the api-ordered vocabulary owned by the reversal
// axis itself.
const StatusPaid = "paid"

// Product kinds stored in topup_products.kind. Empty means credits for rows
// written before the kind columns existed.
const (
	ProductKindCredits = "credits"
	ProductKindStorage = "storage"
)

// ReferencePayment is the shared ledger reference-key prefix; the reclaim key is
// "payment:<orderID>", matching the issuance key so the provider-side revoke
// resolves the same issued grant.
const ReferencePayment = "payment:"

// ReferencePaymentReversal is the billing ledger reference-key prefix for a
// credits-order reversal: "payment_reversal:<orderID>", so a resume replay hits
// the same idempotent reversal record and never deducts twice.
const ReferencePaymentReversal = "payment_reversal:"

// Administrator write audit vocabulary of the refund axis. The action name
// follows the payment.admin_* convention and is the only place this string
// exists: the surface never spells an audit action.
const (
	ActionAdminOrderRefund = "payment.admin_order_refund"
	TargetTypeOrder        = "payment_order"
)

// ValidateActor normalizes the administrator actor resolved by the surface and
// refuses an empty one. The actor may only come from the live session: the
// surface re-validates here so a future surface that forgets the gate cannot
// write an anonymously attributed state change.
func ValidateActor(actorUserID string) (string, error) {
	actor := strings.TrimSpace(actorUserID)
	if actor == "" {
		return "", Invalid("payment: an administrator actor is required for an administrator write")
	}
	return actor, nil
}

// AuditEntry builds one governance entry for a refund administrator write.
// RequestID and TraceID share one freshly minted identity so a caller that has
// no request correlation still leaves a traceable row; the entry id itself is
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

// IsStorageKind reports whether the product kind sells a storage entitlement.
// The empty legacy kind is a credits order, matching the checkout rule.
func IsStorageKind(kind string) bool {
	return kind == ProductKindStorage
}
