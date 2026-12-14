package api

import (
	"context"
	"encoding/json"
	"time"
)

// Values is the persistence port this capability needs and does not own: it is
// declared here, implemented by capability/policysettings/store and injected by
// assembly/, so the domain never imports its own adapter.
//
// Three methods, no transaction handle, no cache: a write is one statement
// against the shared table, so a second instance reads it immediately.
type Values interface {
	Get(ctx context.Context, key string) (Setting, bool, error)
	Set(ctx context.Context, setting Setting) error
	Snapshot(ctx context.Context, keys []string) (map[string]Setting, error)
}

// Version is the version-broadcast port: one method, one key. It is the only
// message other instances receive, and it is optional — a nil Version puts the
// capability in a degraded topology that Module.VersionBroadcastEnabled reports
// explicitly instead of silently pretending a broadcast happened.
type Version interface {
	Publish(ctx context.Context, versionKey string) error
}

// Deps is the complete dependency statement of the capability: one persistence
// port, one optional broadcast port, and two injected pure functions.
type Deps struct {
	// Values is the required persistence port.
	Values Values
	// Now is injected so created_at / updated_at are deterministic in tests.
	Now func() time.Time
	// Version is the optional broadcast port; nil means degraded, but visible.
	Version Version
	// Validate is the optional schema gate for a value. When nil the built-in
	// rule applies: the value must be valid, non-null JSON. When set it is an
	// additional gate — the built-in check still runs, because the column is
	// value_json and a non-JSON row would corrupt every reader.
	Validate func(key string, raw json.RawMessage) error
}
