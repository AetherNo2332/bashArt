package api

import (
	"context"
	"time"
)

// Store is the persistence port: it owns the email_logs table and the single
// mail_config row.
type Store interface {
	LogDelivery(ctx context.Context, entry EmailLog) error
	PurgeLogs(ctx context.Context, before time.Time) (int64, error)
	GetConfig(ctx context.Context) (ConfigRow, bool, error)
	SaveConfig(ctx context.Context, row ConfigRow) error
	ListLogs(ctx context.Context, query EmailLogQuery) ([]EmailLog, int64, error)
	LogStats(ctx context.Context, since time.Time) (map[string]int64, error)
}

// Sender is the outbound transport port: one Send call delivers one plain-text
// message. A nil Sender in Deps means the transport is not configured and
// Deliver fails closed without writing a log row.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Lease is the shared distributed lease the retention job takes before it
// deletes: several instances may run, exactly one purges.
type Lease interface {
	TryAcquire(ctx context.Context, key string, ttl time.Duration) (release func() error, ok bool, err error)
}

// Deps is the complete dependency statement of the mail capability.
type Deps struct {
	// Store is the delivery-log table and the admin config row (repository
	// adapter in assembly).
	Store Store
	// Lease is the shared KV lease used by retention.
	Lease Lease
	// Sender is the process transport (SMTP in production). Optional at
	// construction: nil means mail is not configured and Deliver fails closed
	// with api.ErrUnavailable before writing any log row.
	Sender Sender
	// Whitelist reads the allowed recipient domains from policysettings.
	// nil fails closed: an unwired policy is a wiring fault, never allow-all.
	Whitelist func(ctx context.Context) ([]string, error)
	// Now is injected so every timestamp decision is deterministic in tests.
	Now func() time.Time
	// NewID mints delivery-log row ids.
	NewID func() (string, error)
}
