package mail

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/delivery"
	"bashart/backend/capability/mail/policy"
	"bashart/backend/capability/mail/retention"
	"bashart/backend/foundation/errclass"
)

// Module is the mail capability aggregate. It composes three invariants:
// delivery (send once + durable log row), policy (recipient domain admission)
// and retention (90-day log purge under a shared lease). It holds only
// immutable references.
type Module struct {
	deps      api.Deps
	delivery  *delivery.T
	policy    *policy.T
	retention *retention.T
}

var _ api.Mail = (*Module)(nil)

// New is the only constructor of the mail capability. Every port except Sender
// is validated here, so a wiring mistake fails at construction instead of at
// the first verification mail. A nil Sender means the process has no mail
// transport configured: Deliver fails closed (api.ErrUnavailable) without
// writing a delivery-log row.
func New(deps api.Deps) (*Module, error) {
	switch {
	case deps.Store == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "mail.wiring", "api.Deps.Store is required")
	case deps.Lease == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "mail.wiring", "api.Deps.Lease is required")
	case deps.Whitelist == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "mail.wiring", "api.Deps.Whitelist is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "mail.wiring", "api.Deps.Now and api.Deps.NewID are required")
	}
	inner, err := delivery.New(delivery.Deps{
		Ports: deliveryPorts{store: deps.Store, sender: deps.Sender},
		Now:   deps.Now,
		NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	admission, err := policy.New(policy.Deps{Whitelist: deps.Whitelist})
	if err != nil {
		return nil, err
	}
	sweeper, err := retention.New(retention.Deps{
		Ports: retentionPorts{lease: deps.Lease, store: deps.Store},
	})
	if err != nil {
		return nil, err
	}
	return &Module{deps: deps, delivery: inner, policy: admission, retention: sweeper}, nil
}

// Deliver is the single outbound path: it sends through the configured
// transport and records the outcome. Without a configured transport it fails
// closed before any log row is written.
func (m *Module) Deliver(ctx context.Context, delivery api.Delivery) error {
	if m.deps.Sender == nil {
		return fmt.Errorf("%w: mail transport is not wired", api.ErrUnavailable)
	}
	return m.delivery.Deliver(ctx, delivery)
}

// EmailAllowed answers the recipient-domain admission policy (fail closed).
func (m *Module) EmailAllowed(ctx context.Context, email string) (bool, error) {
	return m.policy.Allowed(ctx, email)
}

// Sweep runs the delivery-log retention job and reports what happened.
func (m *Module) Sweep(ctx context.Context, now time.Time) (deleted int64, skipped bool, err error) {
	swept, err := m.retention.Sweep(ctx, now)
	if err != nil {
		return 0, false, err
	}
	return swept.Deleted, swept.Skipped, nil
}

// deliveryPorts joins the log store and the transport into the one port
// surface the delivery invariant declares.
type deliveryPorts struct {
	store  api.Store
	sender api.Sender
}

func (p deliveryPorts) LogDelivery(ctx context.Context, entry api.EmailLog) error {
	return p.store.LogDelivery(ctx, entry)
}

func (p deliveryPorts) Send(ctx context.Context, to, subject, body string) error {
	return p.sender.Send(ctx, to, subject, body)
}

// retentionPorts joins the shared lease and the log store into the one port
// surface the retention invariant declares.
type retentionPorts struct {
	lease api.Lease
	store api.Store
}

func (p retentionPorts) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	return p.lease.TryAcquire(ctx, key, ttl)
}

func (p retentionPorts) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return p.store.PurgeLogs(ctx, before)
}