// Package worker defines the Agent worker-facing trust boundary: the principal
// carried by worker requests, signing-key admission and the owner/ID checks
// shared with internal/identity. It contains no persistence or product types.
package worker

import (
	"errors"
	"strings"

	identityworker "yingce/backend/internal/identity/worker"
)

// MinSigningKeyBytes is the minimum HMAC key length accepted for run grants.
const MinSigningKeyBytes = 32

var (
	// ErrIncompletePrincipal rejects principals missing any lease identity field.
	ErrIncompletePrincipal = errors.New("agent worker principal is incomplete")
	// ErrInvalidSigningKey rejects short or empty signing material.
	ErrInvalidSigningKey = errors.New("agent worker signing key is too short")
)

// Principal is the authenticated worker identity for one run lease. Every field
// is required: empty values must fail closed instead of defaulting to a worker.
type Principal struct {
	WorkerID string
	UserID   string
	Owner    string
	RunID    string
	Epoch    int64
}

// Validate checks the complete principal and the owner-suffix binding.
func (p Principal) Validate() error {
	if strings.TrimSpace(p.WorkerID) == "" || strings.TrimSpace(p.UserID) == "" ||
		strings.TrimSpace(p.Owner) == "" || strings.TrimSpace(p.RunID) == "" || p.Epoch <= 0 {
		return ErrIncompletePrincipal
	}
	if !identityworker.OwnsOwner(p.WorkerID, p.Owner) {
		return ErrIncompletePrincipal
	}
	return nil
}

// Matches reports whether the principal is valid and still describes the same
// user, run, owner and lease epoch. Any mismatch fails closed.
func (p Principal) Matches(userID, runID, owner string, epoch int64) bool {
	if p.Validate() != nil {
		return false
	}
	return p.UserID == userID && p.RunID == runID && p.Owner == owner && p.Epoch == epoch
}

// SigningKey copies the configured grant key, rejecting anything shorter than
// MinSigningKeyBytes. The returned slice is safe for the caller to retain.
func SigningKey(value string) ([]byte, error) {
	if len(value) < MinSigningKeyBytes {
		return nil, ErrInvalidSigningKey
	}
	return append([]byte(nil), value...), nil
}

// ValidID and OwnsOwner stay single-sourced in internal/identity; this package
// only exposes them to Agent runtime callers.
func ValidID(id string) bool { return identityworker.ValidID(id) }

// OwnsOwner reports whether owner carries the worker's "<workerID>:<suffix>" shape.
func OwnsOwner(workerID, owner string) bool { return identityworker.OwnsOwner(workerID, owner) }
