package mail

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/api/contracttest"
)

func newAdminConfigModule(t *testing.T) (*Module, *contracttest.Fixture) {
	t.Helper()
	fixture := contracttest.NewFixture()
	// Start from the unsaved state: the shared delivery fixture seeds an enabled
	// config so delivery tests can send without first saving one.
	fixture.Store.HasConfig = false
	fixture.Store.Config = api.ConfigRow{}
	module, err := New(fixture.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return module, fixture
}

func TestAdminConfig_FirstSaveCreatesRevisionOneAndKeepsSecretOutOfProjection(t *testing.T) {
	module, fixture := newAdminConfigModule(t)
	ctx := context.Background()

	empty, err := module.GetAdminConfig(ctx)
	if err != nil {
		t.Fatalf("get empty config: %v", err)
	}
	if empty.Enabled || empty.Host != "" || empty.HasPassword || empty.Revision != 0 {
		t.Fatalf("unsaved projection = %+v, want the zero value", empty)
	}

	saved, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{
		Enabled: true, Host: " smtp.example.com ", Port: 587, Username: "relay",
		Password: "smtp-secret", Encryption: "STARTTLS",
		FromEmail: "ops@example.com", FromName: "Ops",
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !saved.Enabled || saved.Host != "smtp.example.com" || saved.Port != 587 ||
		saved.Username != "relay" || saved.Encryption != "starttls" ||
		saved.FromEmail != "ops@example.com" || saved.FromName != "Ops" {
		t.Fatalf("saved projection = %+v", saved)
	}
	if !saved.HasPassword {
		t.Fatal("HasPassword = false after saving a password")
	}
	if saved.UpdatedBy != "admin-1" || saved.Revision != 1 || !saved.UpdatedAt.Equal(fixture.Now) {
		t.Fatalf("saved audit fields = %+v", saved)
	}
	if len(fixture.Store.SavedConfigs) != 1 || fixture.Store.SavedConfigs[0].Password != "smtp-secret" {
		t.Fatalf("saved rows = %+v, want one row carrying the merged credential to the store", fixture.Store.SavedConfigs)
	}

	// The stored row (returned by the trusted store port) projects without the
	// password; only HasPassword is public.
	got, err := module.GetAdminConfig(ctx)
	if err != nil {
		t.Fatalf("get saved config: %v", err)
	}
	if got != saved {
		t.Fatalf("GetAdminConfig = %+v, want the saved projection %+v", got, saved)
	}
}

func TestAdminConfig_UpdateBumpsRevisionAndEmptyPasswordKeepsStoredCredential(t *testing.T) {
	module, fixture := newAdminConfigModule(t)
	ctx := context.Background()

	if _, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Password: "stored-secret", Encryption: "tls", FromEmail: "ops@example.com",
	}); err != nil {
		t.Fatalf("first save: %v", err)
	}
	updated, err := module.UpdateAdminConfig(ctx, "admin-2", api.AdminConfigRequest{
		Enabled: true, Host: "smtp2.example.com", Port: 465, Username: "relay",
		Password: "", Encryption: "tls", FromEmail: "ops@example.com", FromName: "Ops Two",
	})
	if err != nil {
		t.Fatalf("second save: %v", err)
	}
	if updated.Revision != 2 || updated.Host != "smtp2.example.com" || !updated.HasPassword {
		t.Fatalf("updated projection = %+v", updated)
	}
	if updated.UpdatedBy != "admin-2" || !updated.UpdatedAt.Equal(fixture.Now) {
		t.Fatalf("updated audit fields = %+v", updated)
	}
	if len(fixture.Store.SavedConfigs) != 2 {
		t.Fatalf("saved rows = %d, want 2", len(fixture.Store.SavedConfigs))
	}
	if got := fixture.Store.SavedConfigs[1].Password; got != "stored-secret" {
		t.Fatalf("kept password = %q, want the previously stored credential", got)
	}
	if !fixture.Store.SavedConfigs[1].CreatedAt.Equal(fixture.Store.SavedConfigs[0].CreatedAt) {
		t.Fatalf("CreatedAt changed across updates: %+v", fixture.Store.SavedConfigs)
	}
}

func TestAdminConfig_InvalidEnabledRequestIsRejectedBeforeAnyWrite(t *testing.T) {
	module, fixture := newAdminConfigModule(t)
	_, err := module.UpdateAdminConfig(context.Background(), "admin-1", api.AdminConfigRequest{
		Enabled: true, Host: "", Port: 587, FromEmail: "ops@example.com",
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid update error = %v, want api.ErrInvalid", err)
	}
	if len(fixture.Store.SavedConfigs) != 0 {
		t.Fatalf("invalid request wrote %d rows", len(fixture.Store.SavedConfigs))
	}
}

func TestAdminConfig_StoreFailuresAreReportedAsUnavailable(t *testing.T) {
	ctx := context.Background()

	module, fixture := newAdminConfigModule(t)
	fixture.Store.ConfigErr = errors.New("db down")
	if _, err := module.GetAdminConfig(ctx); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("GetAdminConfig read failure = %v, want api.ErrUnavailable", err)
	}
	if _, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{Enabled: false}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("UpdateAdminConfig read failure = %v, want api.ErrUnavailable", err)
	}

	module, fixture = newAdminConfigModule(t)
	fixture.Store.SaveConfigErr = errors.New("db down")
	if _, err := module.UpdateAdminConfig(ctx, "admin-1", api.AdminConfigRequest{Enabled: false}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("UpdateAdminConfig write failure = %v, want api.ErrUnavailable", err)
	}
}
