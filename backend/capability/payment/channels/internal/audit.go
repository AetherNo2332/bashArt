package internal

import (
	"strings"
	"time"

	auditmodel "bashart/backend/foundation/audit"
)

// Governance audit vocabulary of the channel management plane. The strings
// live only here so a reviewer can list every audited write of the plane from
// one block, and the surface never spells an action itself.
const (
	ActionChannelConfigSave = "payment.channel_config_save"
	ActionChannelEnable     = "payment.channel_enable"
	ActionProductCreate     = "payment.product_create"
	ActionProductUpdate     = "payment.product_update"
	ActionProductActive     = "payment.product_active"
	ActionSettingsUpdate    = "payment.settings_update"

	TargetTypeChannelConfig = "payment_channel_config"
	TargetTypeProduct       = "payment_product"
	TargetTypeSettings      = "payment_settings"
)

// ValidateActor normalizes an administrator actor and refuses an empty one.
// The surface re-validates here so a future surface that forgets its gate
// cannot write an unaudited or anonymously attributed state change.
func ValidateActor(actorUserID string) (string, error) {
	actor := strings.TrimSpace(actorUserID)
	if actor == "" {
		return "", ConfigInvalid("an administrator actor is required for a management write")
	}
	return actor, nil
}

// Entry builds one governance entry for a management write. RequestID and
// TraceID share one freshly minted identity so a caller with no correlation
// still leaves a traceable row; CreatedAt is the injected clock so a pinned
// test clock produces a byte-identical entry.
func Entry(actor, action, targetType, targetID, summary string, metadata map[string]string,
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
