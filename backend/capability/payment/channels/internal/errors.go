// Package internal holds the pure validation, sealing and masking rules of the
// channel configuration plane. It performs no IO and holds no state: the
// channels facade passes it values through arguments and classifies the
// returned errors by errors.Is against the api sentinels.
package internal

import (
	"errors"
	"fmt"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/credential"
)

// ConfigInvalid classifies a caller's configuration mistake.
func ConfigInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrConfigInvalid, fmt.Sprintf(format, args...))
}

// ChannelNotFound classifies a channel id absent from the catalog or store.
func ChannelNotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrChannelNotFound, fmt.Sprintf(format, args...))
}

// Unsupported classifies an operation a manifest does not declare.
func Unsupported(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrUnsupportedOperation, fmt.Sprintf(format, args...))
}

// VersionConflict classifies a lost concurrent version race.
func VersionConflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrVersionConflict, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel,
// preserving any already-classified error so callers keep their reason.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrSignatureInvalid,
		api.ErrGatewayUnavailable, api.ErrChannelNotFound, api.ErrConfigInvalid,
		api.ErrUnsupportedOperation, api.ErrVersionConflict,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// SealError classifies a credential codec failure. A key/association problem
// is a wiring mistake (ClassInvalid at construction, caught by New), but an
// authentication failure on read means the stored token cannot be trusted, so
// it is surfaced as a store error rather than leaking plaintext.
func SealError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, credential.ErrAuthFailed) || errors.Is(err, credential.ErrMalformed) ||
		errors.Is(err, credential.ErrNotSealed) {
		return fmt.Errorf("%w: channel secret token: %v", api.ErrStoreUnavailable, err)
	}
	return ConfigInvalid("secret codec: %v", err)
}
