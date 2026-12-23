// axis: payment.settings | root: T

// Package settings holds the singleton payment currency/rate setting: the
// default currency (CNY or USD) and the fixed-point USD->CNY rate. It declares
// its own narrow persistence port; the module root wires the api.ChannelConfigs
// port onto it. The governance audit entry rides the same transaction as the
// settings row.
package settings

import (
	"context"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/settings/internal"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// store is the settings persistence seam. Methods mirror the settings half of
// api.ChannelConfigs without naming that port; the module root wires the store
// onto this local interface.
type store interface {
	GetSettings(ctx context.Context) (api.PaymentSettings, error)
	SaveSettingsThen(ctx context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error)
}

// Deps is the settings facade's dependency statement.
type Deps struct {
	Store store
	Audit auditmodel.Sink
	Now   func() time.Time
	NewID func() (string, error)
}

// T is the settings facade. It holds no state beyond the immutable Deps.
type T struct {
	store store
	audit auditmodel.Sink
	now   func() time.Time
	newID func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Audit == nil || deps.Now == nil || deps.NewID == nil {
		return nil, api.ErrInvalidRequest
	}
	return &T{store: deps.Store, audit: deps.Audit, now: deps.Now, newID: deps.NewID}, nil
}

// GetPaymentSettings returns the singleton settings. An unset row is the zero
// value; the caller (assembly) supplies the application default when needed.
func (t *T) GetPaymentSettings(ctx context.Context) (api.PaymentSettings, error) {
	settings, err := t.store.GetSettings(ctx)
	if err != nil {
		return api.PaymentSettings{}, internal.StoreError(err)
	}
	return settings, nil
}

// UpdatePaymentSettings validates and stores the singleton settings, with a
// governance audit entry in the same transaction. The actor comes from the
// live surface session and is re-validated here.
func (t *T) UpdatePaymentSettings(ctx context.Context, actorUserID string, w api.PaymentSettingsWrite) (api.PaymentSettings, error) {
	actor := strings.TrimSpace(actorUserID)
	if actor == "" {
		return api.PaymentSettings{}, internal.ConfigInvalid("an administrator actor is required for a settings write")
	}
	validated, err := internal.ValidateWrite(w)
	if err != nil {
		return api.PaymentSettings{}, err
	}
	requestID, err := t.newID()
	if err != nil {
		return api.PaymentSettings{}, err
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "payment.settings_update",
		TargetType:  "payment_settings",
		TargetID:    "singleton",
		Summary:     "admin updated payment currency and USD/CNY rate",
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"default_currency": validated.DefaultCurrency,
			"usd_cny_rate":     strconv.FormatInt(validated.USDCNYRateMicros, 10),
		},
		CreatedAt: t.now().UTC(),
	}
	settings := api.PaymentSettings{
		DefaultCurrency:  validated.DefaultCurrency,
		USDCNYRateMicros: validated.USDCNYRateMicros,
		UpdatedAt:        t.now().UTC(),
		UpdatedBy:        actor,
	}
	stored, err := t.store.SaveSettingsThen(ctx, settings, func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, entry)
	})
	if err != nil {
		return api.PaymentSettings{}, internal.StoreError(err)
	}
	return stored, nil
}
