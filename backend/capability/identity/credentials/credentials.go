// axis: identity.credentials | root: T

// Package credentials enforces one invariant: what a username/password pair is
// allowed to look like, and how it is hashed. Both registration and password
// change call Validate, so the 72-byte UTF-8 limit cannot drift between paths.
package credentials

import (
	"fmt"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/credentials/internal"
	"golang.org/x/crypto/bcrypt"
)

// Deps fixes the bcrypt work factor. It is a zero-port subpackage: bcrypt is a
// pure function library.
type Deps struct {
	// Cost defaults to bcrypt.DefaultCost when zero.
	Cost int
}

// T is the credential policy. It is stateless and safe for concurrent use.
type T struct {
	cost int
}

// New validates the work factor.
func New(deps Deps) (*T, error) {
	cost := deps.Cost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("%w: bcrypt cost %d outside [%d,%d]", api.ErrInvalid, cost, bcrypt.MinCost, bcrypt.MaxCost)
	}
	return &T{cost: cost}, nil
}

// Validate enforces the username shape and the password rule. The password rule
// is rune length >= 8 AND UTF-8 byte length <= 72: bcrypt refuses anything longer
// and silently truncating would let two different passwords verify the same hash.
func (t *T) Validate(username, password string) error {
	if !internal.ValidUsername(username) {
		return fmt.Errorf("%w: username must match %s", api.ErrInvalid, internal.UsernamePattern)
	}
	if !internal.ValidPassword(password) {
		return fmt.Errorf("%w: password must be at least %d characters and at most %d UTF-8 bytes",
			api.ErrInvalid, internal.MinPasswordRunes, internal.MaxPasswordBytes)
	}
	return nil
}

// Hash validates and bcrypt-hashes the password.
func (t *T) Hash(password string) (string, error) {
	if !internal.ValidPassword(password) {
		return "", fmt.Errorf("%w: password length out of range", api.ErrInvalid)
	}
	digest, err := bcrypt.GenerateFromPassword([]byte(password), t.cost)
	if err != nil {
		return "", fmt.Errorf("%w: hashing failed", api.ErrInvalid)
	}
	return string(digest), nil
}

// Verify compares a password against a stored hash. Any mismatch is the uniform
// ErrUnauthenticated, so a caller cannot distinguish "wrong password" from
// "no such account" when the capability adds the dummy verification.
func (t *T) Verify(hash, password string) error {
	if hash == "" {
		return fmt.Errorf("%w: no password on the account", api.ErrUnauthenticated)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return fmt.Errorf("%w: password mismatch", api.ErrUnauthenticated)
	}
	return nil
}
