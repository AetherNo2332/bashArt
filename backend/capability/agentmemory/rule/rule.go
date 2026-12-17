// Package rule holds the pure agent memory rules: entry validation, the
// owner/scope-qualified storage key and visibility (owner + scope + TTL).
// Persistence is owned by capability/agent/store; this package never opens a DB.
package rule

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalid is the classified invalid-declaration failure family.
var ErrInvalid = errors.New("agentmemory: invalid entry")

// Scope is the business scope a memory entry belongs to.
type Scope struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Entry is one long-term memory record. Version is a monotonic per-record
// counter used by the store's CAS; ExpiresAt nil means no expiry.
type Entry struct {
	ID          string     `json:"id"`
	OwnerUserID string     `json:"owner_user_id"`
	Scope       Scope      `json:"scope"`
	Namespace   string     `json:"namespace,omitempty"`
	Key         string     `json:"key"`
	Content     string     `json:"content"`
	Version     int64      `json:"version"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// Deps is an explicit empty dependency statement: the rules are pure.
type Deps struct{}

// T is the immutable rule set.
type T struct{}

// New returns the pure rule set. There is nothing configurable.
func New(deps Deps) (*T, error) {
	_ = deps
	return &T{}, nil
}

const (
	maxKeyLen     = 200
	maxContentLen = 20000
	maxNamespace  = 64
	defaultNS     = "default"
)

func normalizedNamespace(ns string) string {
	if strings.TrimSpace(ns) == "" {
		return defaultNS
	}
	return ns
}

// Validate rejects incomplete or oversized entries and control characters.
// OwnerUserID and Scope are mandatory: an unscoped memory record is invalid.
func (t *T) Validate(e Entry) error {
	if strings.TrimSpace(e.OwnerUserID) == "" || strings.ContainsAny(e.OwnerUserID, "\x00") {
		return fmt.Errorf("%w: owner_user_id is required", ErrInvalid)
	}
	if strings.TrimSpace(e.Scope.Type) == "" || strings.TrimSpace(e.Scope.ID) == "" ||
		strings.ContainsAny(e.Scope.Type+e.Scope.ID, "\x00") {
		return fmt.Errorf("%w: scope type and id are required", ErrInvalid)
	}
	if strings.TrimSpace(e.Key) == "" || len(e.Key) > maxKeyLen || strings.ContainsAny(e.Key, "\x00") {
		return fmt.Errorf("%w: key must be 1..200 characters without NUL", ErrInvalid)
	}
	if len(e.Content) > maxContentLen {
		return fmt.Errorf("%w: content exceeds %d characters", ErrInvalid, maxContentLen)
	}
	ns := normalizedNamespace(e.Namespace)
	if len(ns) > maxNamespace || strings.ContainsAny(ns, "\x00") {
		return fmt.Errorf("%w: namespace is too long or contains NUL", ErrInvalid)
	}
	if e.Version < 0 {
		return fmt.Errorf("%w: version must not be negative", ErrInvalid)
	}
	return nil
}

// StorageKey is the only storage identity: owner and scope are part of the
// key so two accounts (or two scopes of one account) can never collide.
func (t *T) StorageKey(e Entry) (string, error) {
	if err := t.Validate(e); err != nil {
		return "", err
	}
	return "owner:" + e.OwnerUserID + "\x00scope:" + e.Scope.Type + "/" + e.Scope.ID +
		"\x00ns:" + normalizedNamespace(e.Namespace) + "\x00key:" + e.Key, nil
}

// Visible reports whether an entry may be read by owner in scope at now: the
// owner and exact scope must match and an expired entry is not visible.
func (t *T) Visible(e Entry, owner string, scope Scope, now time.Time) bool {
	if strings.TrimSpace(owner) == "" || owner != e.OwnerUserID {
		return false
	}
	if scope.Type != e.Scope.Type || scope.ID != e.Scope.ID {
		return false
	}
	if e.ExpiresAt != nil && !e.ExpiresAt.After(now) {
		return false
	}
	return true
}
