// Package internal holds the pure grant-ledger read-model rules: the four-state
// lifecycle derivation and the active-grant summary. It has no IO, no state and
// no sibling capability import: every result is a function of the grant rows
// and the injected clock passed in.
package internal

import (
	"time"

	"bashart/backend/capability/storagequota/api"
)

// State is the derived lifecycle state of one grant ledger row.
type State string

const (
	// StateActive: not revoked, its start window has passed, and it has not
	// expired (a zero ExpiresAt means permanent).
	StateActive State = "active"
	// StateRevoked: an administrator issuance or payment reclaim marked the
	// row revoked; the row is retained but no longer counts.
	StateRevoked State = "revoked"
	// StateExpired: ExpiresAt is non-zero and not later than now.
	StateExpired State = "expired"
	// StateNotStarted: StartsAt is non-zero and still in the future.
	StateNotStarted State = "not_started"
)

// DeriveState derives one grant's lifecycle state at now. The order is
// decisive: revocation wins over time expiry, then the start window, then
// active.
func DeriveState(g api.StorageGrant, now time.Time) State {
	if !g.RevokedAt.IsZero() {
		return StateRevoked
	}
	if !g.ExpiresAt.IsZero() && !g.ExpiresAt.After(now) {
		return StateExpired
	}
	if !g.StartsAt.IsZero() && g.StartsAt.After(now) {
		return StateNotStarted
	}
	return StateActive
}

// IsActive reports whether the row counts toward the effective capacity:
// revoked_at NULL, starts_at has passed, expires_at NULL or in the future.
func IsActive(g api.StorageGrant, now time.Time) bool {
	return DeriveState(g, now) == StateActive
}

// Summary returns the bytes of every active grant and the earliest ExpiresAt
// among active grants that expire. A permanent active grant (zero ExpiresAt)
// contributes bytes but no expiry. The returned time.Time is zero when there
// is no expiring active grant.
func Summary(grants []api.StorageGrant, now time.Time) (bytes int64, nextExpiresAt time.Time) {
	for _, g := range grants {
		if !IsActive(g, now) {
			continue
		}
		bytes += g.Bytes
		if g.ExpiresAt.IsZero() {
			continue
		}
		if nextExpiresAt.IsZero() || g.ExpiresAt.Before(nextExpiresAt) {
			nextExpiresAt = g.ExpiresAt
		}
	}
	return bytes, nextExpiresAt
}
