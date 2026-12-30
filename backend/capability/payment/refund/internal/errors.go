package internal

import (
	"errors"
	"fmt"

	"bashart/backend/capability/payment/api"
)

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// NotFound classifies a missing product or payment order.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence or upstream-ledger failure in the capability's
// own sentinel. A classified error passes through; an unclassified driver or
// transport problem becomes ErrStoreUnavailable so a caller never parses driver
// strings to decide what happened.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrGatewayUnavailable,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
