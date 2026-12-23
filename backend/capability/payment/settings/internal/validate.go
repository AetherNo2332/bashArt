// Package internal holds the pure validation of the singleton payment
// settings. It performs no IO and classifies every failure with the api's
// ErrConfigInvalid sentinel.
package internal

import (
	"errors"
	"fmt"

	"bashart/backend/capability/payment/api"
)

// ConfigInvalid classifies a settings field that fails validation.
func ConfigInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrConfigInvalid, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure without swallowing an already
// classified error.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrConfigInvalid) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// ValidateWrite normalizes a settings write. Only CNY and USD are accepted as
// the default currency, and the USD->CNY rate must be strictly positive in
// micros (1_000_000 means 1 USD = 1 CNY). A non-positive rate would make every
// conversion meaningless, so it is refused rather than defaulted.
func ValidateWrite(w api.PaymentSettingsWrite) (api.PaymentSettingsWrite, error) {
	switch w.DefaultCurrency {
	case "CNY", "USD":
	default:
		return api.PaymentSettingsWrite{}, ConfigInvalid("default currency must be CNY or USD")
	}
	if w.USDCNYRateMicros <= 0 {
		return api.PaymentSettingsWrite{}, ConfigInvalid("usd_cny_rate_micros must be positive")
	}
	return w, nil
}
