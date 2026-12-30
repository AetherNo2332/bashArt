package mail

import (
	"context"
	"fmt"
	"net/mail"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/config"
	"bashart/backend/capability/mail/delivery"
	"bashart/backend/capability/mail/policy"
	"bashart/backend/capability/mail/retention"
	"bashart/backend/foundation/errclass"
	mailmodel "bashart/backend/foundation/mail"
)

// Module is the mail capability aggregate. It composes the delivery invariant
// (send once + durable log row), the policy invariant (recipient domain
// admission), the retention invariant (90-day log purge under a shared lease)
// and the admin-config invariant (validate, keep-credential, project). It holds
// only immutable references.
type Module struct {
	deps      api.Deps
	delivery  *delivery.T
	policy    *policy.T
	retention *retention.T
	config    *config.T
}

var _ api.Mail = (*Module)(nil)

// New is the only constructor of the mail capability. Every port except
// SenderFactory is validated here, so a wiring mistake fails at construction
// instead of at the first verification mail. A nil SenderFactory means the
// process has no mail transport wired: Deliver fails closed
// (api.ErrUnavailable) without writing a delivery-log row.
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
		Ports: deliveryPorts{store: deps.Store},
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
	configFacade, err := config.New(config.Deps{})
	if err != nil {
		return nil, err
	}
	return &Module{
		deps:      deps,
		delivery:  inner,
		policy:    admission,
		retention: sweeper,
		config:    configFacade,
	}, nil
}

// transport resolves the persisted admin config for one delivery attempt and
// builds the outbound transport from it. The row is read on every attempt so
// an UpdateAdminConfig save takes effect immediately without a restart; there
// is no cached sender and no mutable shared state. A missing, disabled,
// unreadable or unusable config fails closed before any log row is written.
func (m *Module) transport(ctx context.Context) (api.Sender, string, error) {
	if m.deps.SenderFactory == nil {
		return nil, "", fmt.Errorf("%w: mail transport is not configured", api.ErrUnavailable)
	}
	row, ok, err := m.deps.Store.GetConfig(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("%w: mail config read failed", api.ErrUnavailable)
	}
	if !ok || !row.Enabled {
		return nil, "", fmt.Errorf("%w: mail transport is not enabled", api.ErrUnavailable)
	}
	from, err := m.config.From(row)
	if err != nil {
		return nil, "", fmt.Errorf("%w: mail config is invalid", api.ErrUnavailable)
	}
	sender, err := m.deps.SenderFactory(mailmodel.TransportConfig{
		Host:       row.Host,
		Port:       row.Port,
		Username:   row.Username,
		Password:   row.Password,
		Encryption: row.Encryption,
		From:       from,
	})
	if err != nil || sender == nil {
		return nil, "", fmt.Errorf("%w: mail transport could not be built", api.ErrUnavailable)
	}
	return sender, row.Host, nil
}

// Deliver is the single outbound path: it resolves the persisted SMTP config,
// sends through the transport built from it and records the outcome. Without
// an enabled, usable transport it fails closed before any log row is written.
func (m *Module) Deliver(ctx context.Context, delivery api.Delivery) error {
	sender, host, err := m.transport(ctx)
	if err != nil {
		return err
	}
	return m.delivery.Deliver(ctx, sender, host, delivery)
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

// GetAdminConfig returns the secret-free projection of the persisted mail
// transport configuration. An unsaved config projects as the zero value.
func (m *Module) GetAdminConfig(ctx context.Context) (api.AdminConfig, error) {
	row, ok, err := m.deps.Store.GetConfig(ctx)
	if err != nil {
		return api.AdminConfig{}, fmt.Errorf("%w: mail config read failed", api.ErrUnavailable)
	}
	if !ok {
		return api.AdminConfig{}, nil
	}
	return m.config.Project(row), nil
}

// UpdateAdminConfig validates the request, keeps the stored credential when the
// request leaves the password empty, persists the merged row and returns the
// secret-free projection. A first save seeds revision 1; every later update
// bumps the stored revision by one.
func (m *Module) UpdateAdminConfig(ctx context.Context, actorID string, req api.AdminConfigRequest) (api.AdminConfig, error) {
	current, ok, err := m.deps.Store.GetConfig(ctx)
	if err != nil {
		return api.AdminConfig{}, fmt.Errorf("%w: mail config read failed", api.ErrUnavailable)
	}
	merged, err := m.config.Merge(current, req, actorID, m.deps.Now())
	if err != nil {
		return api.AdminConfig{}, err
	}
	merged.Revision = 1
	if ok {
		merged.Revision = current.Revision + 1
	}
	if err := m.deps.Store.SaveConfig(ctx, merged); err != nil {
		return api.AdminConfig{}, fmt.Errorf("%w: mail config write failed", api.ErrUnavailable)
	}
	return m.config.Project(merged), nil
}

// SendTestEmail renders and delivers one test message through the transport
// built from the persisted config and records the outcome in the delivery log.
// A malformed recipient is rejected before the transport is touched; a missing,
// disabled or unusable config fails closed and sends nothing.
func (m *Module) SendTestEmail(ctx context.Context, actorID, recipient string) error {
	addr, err := mail.ParseAddress(recipient)
	if err != nil {
		return fmt.Errorf("%w: recipient is not a valid email address", api.ErrInvalid)
	}
	sender, host, err := m.transport(ctx)
	if err != nil {
		return err
	}
	return m.delivery.Deliver(ctx, sender, host, api.Delivery{
		UserID:   actorID,
		Channel:  "email",
		To:       addr.Address,
		Template: api.PurposeTest,
		Subject:  "Test mail",
		Body:     "This is a test mail sent from the admin panel.",
	})
}

// EmailLogs applies the admin filter and pagination and returns the page plus
// the last-24h status counts.
func (m *Module) EmailLogs(ctx context.Context, query api.EmailLogQuery) (api.EmailLogPage, error) {
	logs, total, err := m.deps.Store.ListLogs(ctx, query)
	if err != nil {
		return api.EmailLogPage{}, fmt.Errorf("%w: delivery log read failed", api.ErrUnavailable)
	}
	stats, err := m.deps.Store.LogStats(ctx, m.deps.Now().Add(-24*time.Hour))
	if err != nil {
		return api.EmailLogPage{}, fmt.Errorf("%w: delivery log stats failed", api.ErrUnavailable)
	}
	return api.EmailLogPage{
		Logs:     logs,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
		Last24h:  stats,
	}, nil
}

// deliveryPorts adapts the mail store's log-write method onto the one port
// surface the delivery invariant declares.
type deliveryPorts struct {
	store api.Store
}

func (p deliveryPorts) LogDelivery(ctx context.Context, entry api.EmailLog) error {
	return p.store.LogDelivery(ctx, entry)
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
