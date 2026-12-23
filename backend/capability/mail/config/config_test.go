package config

import (
	"errors"
	"net/mail"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
)

var fixedNow = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func newFacade(t *testing.T) *T {
	t.Helper()
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return facade
}

func TestMerge_DisabledEmptyConfigIsValid(t *testing.T) {
	facade := newFacade(t)
	row, err := facade.Merge(api.ConfigRow{}, api.AdminConfigRequest{Enabled: false}, "admin-1", fixedNow)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if row.Enabled || row.Host != "" || row.Port != 0 {
		t.Fatalf("row = %+v", row)
	}
	if row.UpdatedBy != "admin-1" || !row.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("audit stamps = %q %v", row.UpdatedBy, row.UpdatedAt)
	}
}

func TestMerge_EnabledRequiresHostPortAndFromEmail(t *testing.T) {
	facade := newFacade(t)
	valid := api.AdminConfigRequest{Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com"}
	if _, err := facade.Merge(api.ConfigRow{}, valid, "admin-1", fixedNow); err != nil {
		t.Fatalf("valid enabled config = %v", err)
	}
	cases := []api.AdminConfigRequest{
		{Enabled: true, Host: "smtp.example.com", Port: 0, FromEmail: "ops@example.com"},
		{Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "not-an-address"},
		{Enabled: true, Host: "", Port: 587, FromEmail: "ops@example.com"},
	}
	for _, req := range cases {
		if _, err := facade.Merge(api.ConfigRow{}, req, "admin-1", fixedNow); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("req %+v = %v, want api.ErrInvalid", req, err)
		}
	}
}

func TestMerge_EmptyPasswordKeepsStoredCredential(t *testing.T) {
	facade := newFacade(t)
	current := api.ConfigRow{Password: "stored-secret", CreatedAt: fixedNow.Add(-time.Hour)}
	row, err := facade.Merge(current, api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Username: "relay", Password: "",
	}, "admin-1", fixedNow)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if row.Password != "stored-secret" {
		t.Fatalf("password = %q, want stored secret kept", row.Password)
	}
	if !row.CreatedAt.Equal(current.CreatedAt) {
		t.Fatalf("created_at = %v, want kept", row.CreatedAt)
	}
}

func TestMerge_UsernamePasswordPairingIsEnforced(t *testing.T) {
	facade := newFacade(t)
	// An empty current row keeps an empty password: username alone must fail.
	usernameOnly := api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Username: "relay", Password: "",
	}
	if _, err := facade.Merge(api.ConfigRow{}, usernameOnly, "admin-1", fixedNow); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("username without password = %v, want api.ErrInvalid", err)
	}
	passwordOnly := api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Username: "", Password: "token",
	}
	if _, err := facade.Merge(api.ConfigRow{}, passwordOnly, "admin-1", fixedNow); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("password without username = %v, want api.ErrInvalid", err)
	}
	// A paired current row keeps its secret when the request leaves the password
	// empty and only updates the username.
	paired := api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Username: "relay-2", Password: "",
	}
	row, err := facade.Merge(api.ConfigRow{Username: "relay", Password: "stored"}, paired, "admin-1", fixedNow)
	if err != nil {
		t.Fatalf("paired row update = %v", err)
	}
	if row.Password != "stored" || row.Username != "relay-2" {
		t.Fatalf("row = %+v", row)
	}
}

func TestMerge_NormalizesEncryptionAndFromNameLineBreaks(t *testing.T) {
	facade := newFacade(t)
	row, err := facade.Merge(api.ConfigRow{}, api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Encryption: "STARTTLS", FromName: "Ops\r\nTeam",
	}, "admin-1", fixedNow)
	if err == nil {
		t.Fatal("from name with line break accepted")
	}
	row, err = facade.Merge(api.ConfigRow{}, api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Encryption: "STARTTLS", FromName: "Ops Team",
	}, "admin-1", fixedNow)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if row.Encryption != EncryptionStartTLS {
		t.Fatalf("encryption = %q", row.Encryption)
	}
}

func TestProject_NeverExposesPassword(t *testing.T) {
	facade := newFacade(t)
	public := facade.Project(api.ConfigRow{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Password: "plain-secret", FromEmail: "ops@example.com",
	})
	if !public.HasPassword {
		t.Fatal("HasPassword should be true")
	}
	if public.Username != "relay" {
		t.Fatalf("username = %q", public.Username)
	}
}

func TestFrom_RendersAddressAndOptionalDisplayName(t *testing.T) {
	facade := newFacade(t)
	plain, err := facade.From(api.ConfigRow{FromEmail: "ops@example.com"})
	if err != nil {
		t.Fatalf("from without name: %v", err)
	}
	if plain != "ops@example.com" {
		t.Fatalf("from without name = %q", plain)
	}
	named, err := facade.From(api.ConfigRow{FromEmail: "ops@example.com", FromName: "Ops Team"})
	if err != nil {
		t.Fatalf("from with name: %v", err)
	}
	parsed, err := mail.ParseAddress(named)
	if err != nil {
		t.Fatalf("rendered from %q is not a valid address: %v", named, err)
	}
	if parsed.Address != "ops@example.com" || parsed.Name != "Ops Team" {
		t.Fatalf("rendered from = %+v", parsed)
	}
	if _, err := facade.From(api.ConfigRow{FromEmail: "not-an-address"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid from email error = %v, want api.ErrInvalid", err)
	}
}
