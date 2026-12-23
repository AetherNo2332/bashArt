// axis: policysettings.snapshot | root: Snapshot

// Package snapshot enforces one invariant: a dynamic switch is parsed into a strong
// type or the read fails. It is a pure value package — it performs no IO, takes
// no port, and holds no cache, so the caller always decides when a fresh read
// happens.
package snapshot

import (
	"encoding/json"

	"bashart/backend/capability/policysettings/snapshot/internal"
)

// Deps is the snapshot's complete dependency statement: the raw rows already
// read from the authority. No store, no clock, no broadcast port.
type Deps struct {
	Raw map[string]json.RawMessage
}

// Snapshot is an immutable view over one read. Every method may be called
// concurrently; nothing is cached between calls because the value is built per
// read by the caller.
type Snapshot struct {
	raw map[string]json.RawMessage
}

// New freezes the raw rows into an immutable snapshot. A nil map is a valid
// "nothing configured" snapshot whose readers fail closed per key.
func New(deps Deps) (*Snapshot, error) {
	raw, err := internal.Freeze(deps.Raw)
	if err != nil {
		return nil, err
	}
	return &Snapshot{raw: raw}, nil
}

// Bool parses one switch as a JSON boolean. A missing key or a non-boolean value
// is an error, never false.
func (s *Snapshot) Bool(key string) (bool, error) { return internal.Bool(s.raw, key) }

// Int64 parses one limit as a JSON integer. A missing key or a value that is not
// an integer (a string, a float, null) is an error, never 0.
func (s *Snapshot) Int64(key string) (int64, error) { return internal.Int64(s.raw, key) }

// Strings parses one list as a JSON array of strings. A missing key or a
// non-array value is an error, never nil.
func (s *Snapshot) Strings(key string) ([]string, error) { return internal.Strings(s.raw, key) }

// String parses one row as a JSON string. A missing key or a non-string value
// is an error, never an empty string.
func (s *Snapshot) String(key string) (string, error) { return internal.String(s.raw, key) }
