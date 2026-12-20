// Package contracttest runs the mail capability contract against any
// implementation. It depends only on api/ plus an in-memory implementation of
// every port declared in api/deps.go, so the fact that the fakes fit in this
// file is itself the evidence that the contract exposes ports and not a
// database handle.
package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
)

// Deps aliases the capability dependency statement for consumers: root-level
// tests may not name api/deps.go directly (G3), so they speak this alias.
type Deps = api.Deps

// MemoryStore is the in-memory delivery-log store.
type MemoryStore struct {
	Logs          []api.EmailLog
	Purged        []time.Time
	PurgeRows     int64
	LogErr        error
	PurgeErr      error
	Config        api.ConfigRow
	HasConfig     bool
	ConfigErr     error
	SaveConfigErr error
	SavedConfigs  []api.ConfigRow
}

func (m *MemoryStore) LogDelivery(_ context.Context, entry api.EmailLog) error {
	if m.LogErr != nil {
		return m.LogErr
	}
	m.Logs = append(m.Logs, entry)
	return nil
}

func (m *MemoryStore) PurgeLogs(_ context.Context, before time.Time) (int64, error) {
	if m.PurgeErr != nil {
		return 0, m.PurgeErr
	}
	m.Purged = append(m.Purged, before)
	return m.PurgeRows, nil
}

func (m *MemoryStore) GetConfig(_ context.Context) (api.ConfigRow, bool, error) {
	if m.ConfigErr != nil {
		return api.ConfigRow{}, false, m.ConfigErr
	}
	return m.Config, m.HasConfig, nil
}

func (m *MemoryStore) SaveConfig(_ context.Context, row api.ConfigRow) error {
	if m.SaveConfigErr != nil {
		return m.SaveConfigErr
	}
	m.Config = row
	m.HasConfig = true
	m.SavedConfigs = append(m.SavedConfigs, row)
	return nil
}

func (m *MemoryStore) ListLogs(_ context.Context, _ api.EmailLogQuery) ([]api.EmailLog, int64, error) {
	return m.Logs, int64(len(m.Logs)), nil
}

func (m *MemoryStore) LogStats(_ context.Context, _ time.Time) (map[string]int64, error) {
	return map[string]int64{}, nil
}

// MemoryLease is the in-memory shared lease.
type MemoryLease struct {
	Held     bool
	Err      error
	Acquires int
	Releases int
}

func (m *MemoryLease) TryAcquire(_ context.Context, _ string, _ time.Duration) (func() error, bool, error) {
	if m.Err != nil {
		return nil, false, m.Err
	}
	m.Acquires++
	if m.Held {
		return nil, false, nil
	}
	m.Held = true
	return func() error {
		m.Held = false
		m.Releases++
		return nil
	}, true, nil
}

// MemorySender is the in-memory outbound transport.
type MemorySender struct {
	Calls    int
	LastTo   string
	LastSubj string
	LastBody string
	Err      error
}

func (m *MemorySender) Send(_ context.Context, to, subject, body string) error {
	m.Calls++
	m.LastTo, m.LastSubj, m.LastBody = to, subject, body
	return m.Err
}

// Fixture holds the in-memory ports and what they recorded so a root-level test
// can drive the real module and assert on side effects.
type Fixture struct {
	Store        *MemoryStore
	Lease        *MemoryLease
	Sender       *MemorySender
	Whitelist    []string
	WhitelistErr error
	Now          time.Time
	ID           string
}

// NewFixture returns a fixture wired for a successful delivery inside the
// default whitelisted domain.
func NewFixture() *Fixture {
	return &Fixture{
		Store:     &MemoryStore{PurgeRows: 2},
		Lease:     &MemoryLease{},
		Sender:    &MemorySender{},
		Whitelist: []string{"example.com"},
		Now:       time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		ID:        "log-1",
	}
}

// Deps builds the capability dependency statement from the fixture.
func (f *Fixture) Deps() Deps {
	return Deps{
		Store:  f.Store,
		Lease:  f.Lease,
		Sender: f.Sender,
		Whitelist: func(context.Context) ([]string, error) {
			return f.Whitelist, f.WhitelistErr
		},
		Now:   func() time.Time { return f.Now },
		NewID: func() (string, error) { return f.ID, nil },
	}
}

// Delivery is one valid outbound message for contract exercises.
func Delivery() api.Delivery {
	return api.Delivery{
		UserID: "u1", Channel: "email", To: "alice@example.com",
		Template: "verify_email", Subject: "your code", Body: "code 123456",
	}
}

// Run exercises the public Mail contract with positive and decisive negative
// cases. The consumer calls it from its own root test:
//
//	contracttest.Run(t, func(deps contracttest.Deps) (api.Mail, error) {
//		return mail.New(deps)
//	})
func Run(t *testing.T, newMail func(Deps) (api.Mail, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("deliver_sends_once_and_logs_sent", func(t *testing.T) {
		fixture := NewFixture()
		module, err := newMail(fixture.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if err := module.Deliver(ctx, Delivery()); err != nil {
			t.Fatalf("deliver: %v", err)
		}
		if fixture.Sender.Calls != 1 || fixture.Sender.LastTo != "alice@example.com" ||
			fixture.Sender.LastSubj != "your code" || fixture.Sender.LastBody != "code 123456" {
			t.Fatalf("send = calls %d to %q subject %q body %q",
				fixture.Sender.Calls, fixture.Sender.LastTo, fixture.Sender.LastSubj, fixture.Sender.LastBody)
		}
		if len(fixture.Store.Logs) != 1 {
			t.Fatalf("delivery log rows = %d, want 1", len(fixture.Store.Logs))
		}
		entry := fixture.Store.Logs[0]
		if entry.ID != "log-1" || entry.UserID != "u1" || entry.ToAddress != "alice@example.com" ||
			entry.Template != "verify_email" || entry.Subject != "your code" ||
			entry.Status != "sent" || entry.Error != "" || !entry.CreatedAt.Equal(fixture.Now) {
			t.Fatalf("log entry = %+v", entry)
		}
	})

	t.Run("deliver_failure_is_logged_then_reported_unavailable", func(t *testing.T) {
		fixture := NewFixture()
		fixture.Sender.Err = errors.New("smtp: 451")
		module, err := newMail(fixture.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = module.Deliver(ctx, Delivery())
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
		}
		if fixture.Sender.Calls != 1 || len(fixture.Store.Logs) != 1 {
			t.Fatalf("send calls = %d, logs = %d; want 1 and 1", fixture.Sender.Calls, len(fixture.Store.Logs))
		}
		if fixture.Store.Logs[0].Status != "failed" || fixture.Store.Logs[0].Error != "smtp: 451" {
			t.Fatalf("failed log entry = %+v", fixture.Store.Logs[0])
		}
	})

	t.Run("deliver_without_transport_fails_closed_and_writes_no_log", func(t *testing.T) {
		fixture := NewFixture()
		deps := fixture.Deps()
		deps.Sender = nil
		module, err := newMail(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if err := module.Deliver(ctx, Delivery()); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
		}
		if len(fixture.Store.Logs) != 0 {
			t.Fatalf("delivery log rows = %d, want 0 when the transport is unconfigured", len(fixture.Store.Logs))
		}
	})

	t.Run("email_allowed_matches_whitelist_and_fails_closed", func(t *testing.T) {
		fixture := NewFixture()
		module, err := newMail(fixture.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if allowed, err := module.EmailAllowed(ctx, "alice@example.com"); err != nil || !allowed {
			t.Fatalf("allowed = %v, %v; want true", allowed, err)
		}
		if allowed, err := module.EmailAllowed(ctx, "alice@sub.example.com"); err != nil || !allowed {
			t.Fatalf("subdomain allowed = %v, %v; want true", allowed, err)
		}
		if allowed, err := module.EmailAllowed(ctx, "alice@other.test"); err != nil || allowed {
			t.Fatalf("outside whitelist allowed = %v, %v; want false", allowed, err)
		}

		open := NewFixture()
		open.Whitelist = nil
		module, err = newMail(open.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if allowed, err := module.EmailAllowed(ctx, "anyone@anywhere.test"); err != nil || !allowed {
			t.Fatalf("empty whitelist allowed = %v, %v; want true", allowed, err)
		}

		broken := NewFixture()
		broken.WhitelistErr = errors.New("settings down")
		module, err = newMail(broken.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		allowed, err := module.EmailAllowed(ctx, "alice@example.com")
		if allowed || !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("source failure = (%v, %v); want (false, api.ErrUnavailable)", allowed, err)
		}
	})
}
