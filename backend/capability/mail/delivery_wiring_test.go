package mail

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/api/contracttest"
	mailmodel "bashart/backend/foundation/mail"
)

func TestDeliver_RequiresEnabledUsableConfigBeforeTouchingTheTransportOrLog(t *testing.T) {
	ctx := context.Background()
	send := api.Delivery{
		UserID: "u1", Channel: "email", To: "alice@example.com",
		Template: api.PurposeVerifyEmail, Subject: "your code", Body: "123456",
	}
	cases := []struct {
		name      string
		setup     func(*contracttest.Fixture)
		wantBuilt int
	}{
		{"absent config", func(f *contracttest.Fixture) { f.Store.HasConfig = false; f.Store.Config = api.ConfigRow{} }, 0},
		{"disabled config", func(f *contracttest.Fixture) { f.Store.Config.Enabled = false }, 0},
		{"config read failure", func(f *contracttest.Fixture) { f.Store.ConfigErr = errors.New("db down") }, 0},
		{"factory failure", func(f *contracttest.Fixture) { f.Factory.Err = errors.New("bad transport config") }, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := contracttest.NewFixture()
			tc.setup(fixture)
			module, err := New(fixture.Deps())
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			if err := module.Deliver(ctx, send); !errors.Is(err, api.ErrUnavailable) {
				t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
			}
			if fixture.Sender.Calls != 0 {
				t.Fatalf("transport sent %d messages although the config was unusable", fixture.Sender.Calls)
			}
			if len(fixture.Store.Logs) != 0 {
				t.Fatalf("delivery log rows = %d, want 0 before a transport is built", len(fixture.Store.Logs))
			}
			if len(fixture.Factory.Builds) != tc.wantBuilt {
				t.Fatalf("factory builds = %d, want %d", len(fixture.Factory.Builds), tc.wantBuilt)
			}
		})
	}
}

func TestDeliver_BuildsTransportFromPersistedConfigEachAttempt(t *testing.T) {
	ctx := context.Background()
	fixture := contracttest.NewFixture()
	fixture.Store.Config = api.ConfigRow{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Password: "smtp-secret", Encryption: "starttls",
		FromEmail: "ops@example.com", FromName: "Ops Team", Revision: 3,
	}
	module, err := New(fixture.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.Deliver(ctx, api.Delivery{
		UserID: "u1", Channel: "email", To: "alice@example.com",
		Template: api.PurposeVerifyEmail, Subject: "your code", Body: "123456",
	}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if len(fixture.Factory.Builds) != 1 {
		t.Fatalf("factory builds = %d, want 1", len(fixture.Factory.Builds))
	}
	built := fixture.Factory.Builds[0]
	if built.Host != "smtp.example.com" || built.Port != 587 || built.Username != "relay" ||
		built.Password != "smtp-secret" || built.Encryption != "starttls" {
		t.Fatalf("built config = %+v", built)
	}
	if built.From != `"Ops Team" <ops@example.com>` && built.From != "Ops Team <ops@example.com>" {
		t.Fatalf("built From = %q", built.From)
	}
	entry := fixture.Store.Logs[0]
	if entry.Status != api.StatusSent || entry.Stage != mailmodel.StageComplete ||
		entry.SMTPHost != "smtp.example.com" || entry.DurationMS != 0 {
		t.Fatalf("delivery log = %+v", entry)
	}
}

func TestDeliver_PropagatesFailedTransportStageAndHostIntoTheLog(t *testing.T) {
	ctx := context.Background()
	fixture := contracttest.NewFixture()
	fixture.Store.Config.Host = "smtp-target.example.com"
	fixture.Sender.Err = &mailmodel.SendError{Stage: mailmodel.StageAuth, Err: errors.New("smtp: 535")}
	module, err := New(fixture.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.Deliver(ctx, contracttest.Delivery()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if len(fixture.Store.Logs) != 1 {
		t.Fatalf("delivery log rows = %d, want 1", len(fixture.Store.Logs))
	}
	entry := fixture.Store.Logs[0]
	if entry.Status != api.StatusFailed || entry.Stage != mailmodel.StageAuth || entry.Reason != "smtp: 535" {
		t.Fatalf("failed log = %+v", entry)
	}
	if entry.SMTPHost != "smtp-target.example.com" {
		t.Fatalf("failed log smtp_host = %q, want the targeted host", entry.SMTPHost)
	}
}

func TestSendTestEmail_UsesPersistedConfigAndFailsClosedWhenDisabled(t *testing.T) {
	ctx := context.Background()

	disabled := contracttest.NewFixture()
	disabled.Store.Config.Enabled = false
	module, err := New(disabled.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.SendTestEmail(ctx, "admin-1", "ops@example.com"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("disabled test mail error = %v, want api.ErrUnavailable", err)
	}
	if disabled.Sender.Calls != 0 || len(disabled.Store.Logs) != 0 || len(disabled.Factory.Builds) != 0 {
		t.Fatalf("disabled test mail reached send=%d log=%d build=%d", disabled.Sender.Calls, len(disabled.Store.Logs), len(disabled.Factory.Builds))
	}
	if err := module.SendTestEmail(ctx, "admin-1", "not-an-address"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid recipient error = %v, want api.ErrInvalid", err)
	}

	enabled := contracttest.NewFixture()
	enabled.Store.Config.Host = "smtp-test.example.com"
	module, err = New(enabled.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.SendTestEmail(ctx, "admin-1", "ops@example.com"); err != nil {
		t.Fatalf("test mail: %v", err)
	}
	if enabled.Sender.Calls != 1 || enabled.Sender.LastTo != "ops@example.com" {
		t.Fatalf("test mail send = calls=%d to=%q", enabled.Sender.Calls, enabled.Sender.LastTo)
	}
	if len(enabled.Factory.Builds) != 1 || enabled.Factory.Builds[0].Host != "smtp-test.example.com" {
		t.Fatalf("test mail factory builds = %+v", enabled.Factory.Builds)
	}
	if len(enabled.Store.Logs) != 1 {
		t.Fatalf("test mail log rows = %d, want 1", len(enabled.Store.Logs))
	}
	entry := enabled.Store.Logs[0]
	if entry.UserID != "admin-1" || entry.Template != api.PurposeTest || entry.Purpose != api.PurposeTest ||
		entry.Status != api.StatusSent || entry.Stage != mailmodel.StageComplete || entry.SMTPHost != "smtp-test.example.com" {
		t.Fatalf("test mail log = %+v", entry)
	}
}

func TestUpdateAdminConfig_TakesEffectOnTheNextAttemptWithoutRestart(t *testing.T) {
	ctx := context.Background()
	fixture := contracttest.NewFixture()
	module, err := New(fixture.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{
		Enabled: true, Host: "smtp-new.example.com", Port: 465, Username: "relay-2",
		Password: "new-secret", Encryption: "tls", FromEmail: "alerts@example.com",
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := module.Deliver(ctx, contracttest.Delivery()); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if len(fixture.Factory.Builds) != 1 {
		t.Fatalf("factory builds = %d, want 1", len(fixture.Factory.Builds))
	}
	built := fixture.Factory.Builds[0]
	if built.Host != "smtp-new.example.com" || built.Port != 465 || built.Username != "relay-2" ||
		built.Password != "new-secret" || built.Encryption != "tls" {
		t.Fatalf("built config after update = %+v", built)
	}
	if fixture.Store.Logs[0].SMTPHost != "smtp-new.example.com" {
		t.Fatalf("log host after update = %q", fixture.Store.Logs[0].SMTPHost)
	}

	if _, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{
		Enabled: false, Host: "smtp-new.example.com", Port: 465, Username: "relay-2",
		Encryption: "tls", FromEmail: "alerts@example.com",
	}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := module.Deliver(ctx, contracttest.Delivery()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver after disable error = %v, want api.ErrUnavailable", err)
	}
	if fixture.Sender.Calls != 1 || len(fixture.Factory.Builds) != 1 {
		t.Fatalf("after disable: sends=%d builds=%d, want 1 and 1", fixture.Sender.Calls, len(fixture.Factory.Builds))
	}
	if len(fixture.Store.Logs) != 1 {
		t.Fatalf("after disable: log rows = %d, want still 1", len(fixture.Store.Logs))
	}
}
