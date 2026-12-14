// Package api is the only public surface of capability/policysettings: the
// dynamic strategy and limit centre of the system. Every switch that used to be
// an os.Getenv probe or a hand-rolled feature_flags table is one row of
// system_settings, read through this contract.
//
// The contract is deliberately three operations wide: one key read, one key
// write, one multi-key read. There is no cache, no local file and no process
// environment in it, because none of those can be seen by a second instance —
// the table is the authority and the KV version key is only a hint that it
// changed.
package api

import (
	"context"
	"encoding/json"
	"time"
)

// Store is the whole outward contract of the capability.
type Store interface {
	// Get returns one setting. ok=false means the key has no row yet: an absence
	// is data, not a failure.
	Get(ctx context.Context, key string) (Setting, bool, error)
	// Set validates one raw JSON value, stores it, then broadcasts one version
	// bump through the injected KV port.
	Set(ctx context.Context, actorID, key string, rawJSON json.RawMessage) error
	// Snapshot reads several keys in one round trip.
	Snapshot(ctx context.Context, keys []string) (Snapshot, error)
}

// Setting is one system_settings row with its JSON left undecoded. Decoding is
// the typed readers' job, so one malformed row cannot poison a whole snapshot.
type Setting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy string          `json:"updated_by"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Snapshot is the frozen multi-key read. Values holds the raw JSON of every
// requested key that actually has a row; a requested key missing from Values is
// a configuration hole, and the typed readers fail closed on it instead of
// handing back a zero value (false / 0 / nil).
type Snapshot struct {
	Values map[string]json.RawMessage `json:"values"`
}

// VersionKey is the KV key whose value is the broadcast version of the table.
// Publishing it wakes the other instances; it never replaces the row read,
// because a lost broadcast must degrade to "stale until next read", not to
// "wrong value forever".
const VersionKey = "bashart:policysettings:ver"

// MaxSnapshotKeys caps one multi-key read: an admin endpoint must not be able to
// turn a single request into an unbounded IN(...) list.
const MaxSnapshotKeys = 64

// The dynamic switches this capability owns. Consumers reference these
// constants instead of writing the key string, so a rename is a compile error
// rather than a silently missing row.
const (
	// KeyAutoRefundEnabled gates automatic refunds on failed orders.
	KeyAutoRefundEnabled = "auto_refund_enabled"
	// KeyEmailDomainWhitelist is the JSON array of domains allowed to register.
	KeyEmailDomainWhitelist = "email_domain_whitelist"
	// KeyAllowUserS3 gates user-owned object storage.
	KeyAllowUserS3 = "allow_user_s3"
	// KeySMSEmailRegistration gates SMS/email self-registration.
	KeySMSEmailRegistration = "sms_email_registration"
	// KeyWorkbenchEnabled gates the workbench business domain and its admin
	// maintenance routes. Missing means disabled (fail closed).
	KeyWorkbenchEnabled = "workbench.enabled"
)
