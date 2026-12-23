package api

import (
	"context"
	"time"

	mailmodel "bashart/backend/foundation/mail"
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
// message. The transport is built per delivery attempt from the persisted
// admin config; there is no process-wide static sender and no config means
// delivery fails closed without writing a log row. It is aliased from
// foundation/mail so the process SMTP adapter can implement SenderFactory
// without importing this capability package.
type Sender = mailmodel.Sender

// SenderFactory builds one outbound transport from the persisted mail_config
// row. The process shell owns the concrete SMTP implementation.
type SenderFactory = mailmodel.SenderFactory

// TransportConfig is the persisted mail transport resolved for one delivery
// attempt (host/port/username/password/encryption/from).
type TransportConfig = mailmodel.TransportConfig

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
	// SenderFactory builds the outbound transport from the persisted
	// mail_config row. It is called on every delivery attempt, so an admin
	// save takes effect immediately. nil fails closed with api.ErrUnavailable
	// before any log row is written; a disabled or absent config does the same.
	SenderFactory SenderFactory
	// Whitelist reads the allowed recipient domains from policysettings.
	// nil fails closed: an unwired policy is a wiring fault, never allow-all.
	Whitelist func(ctx context.Context) ([]string, error)
	// Now is injected so every timestamp decision is deterministic in tests.
	Now func() time.Time
	// NewID mints delivery-log row ids.
	NewID func() (string, error)
}
