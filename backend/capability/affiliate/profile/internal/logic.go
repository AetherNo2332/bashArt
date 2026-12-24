// Package internal holds the pure profile rules: user validation and the
// promoter-code derivation from the injected random seed. No port, no clock,
// no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/affiliate/api"
)

// ValidateUserID checks a profile owner identifier.
func ValidateUserID(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return Invalid("affiliate: user_id is required")
	}
	return nil
}

// CodeFromSeed derives one promoter code from a random seed. The seed length
// is the caller's concern; the alphabet and length are the api constants. A
// short seed wraps around deterministically, which is why the injected source
// supplies at least api.CodeLength random bytes.
func CodeFromSeed(seed string) string {
	if seed == "" {
		seed = "0"
	}
	alphabet := api.CodeCharset
	out := make([]byte, api.CodeLength)
	for i := 0; i < api.CodeLength; i++ {
		b := seed[i%len(seed)]
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// StoreError wraps a failure in the capability's own sentinel while keeping an
// already-classified error intact.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrNotFound, api.ErrForbidden} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
