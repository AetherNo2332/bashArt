package assembly_test

import (
	"context"
	"errors"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// TestSlice1_SeedsPolicysettingsDefaults pins the T4.2 startup contract: the
// built-in switches exist with the documented fail-closed defaults, a second
// seed inserts nothing, and unconfigured storage keys are not invented.
func TestSlice1_SeedsPolicysettingsDefaults(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	want := map[string]string{
		policysettingsapi.KeyAutoRefundEnabled:    "false",
		policysettingsapi.KeyEmailDomainWhitelist: "[]",
		policysettingsapi.KeyAllowUserS3:          "false",
		policysettingsapi.KeySMSEmailRegistration: "false",
		policysettingsapi.KeyWorkbenchEnabled:     "false",
	}
	for key, value := range want {
		setting, ok, err := g.graph.Policy.Get(ctx, key)
		if err != nil || !ok {
			t.Fatalf("seeded %s: ok=%v err=%v", key, ok, err)
		}
		if string(setting.Value) != value {
			t.Fatalf("seeded %s value = %s, want %s", key, setting.Value, value)
		}
		if setting.Revision != 1 || setting.UpdatedBy != "system:seed" {
			t.Fatalf("seeded %s = revision %d by %q, want revision 1 by system:seed", key, setting.Revision, setting.UpdatedBy)
		}
	}
	inserted, err := g.graph.Policy.SeedDefaults(ctx)
	if err != nil || inserted != 0 {
		t.Fatalf("second SeedDefaults = (inserted=%d, err=%v), want (0, nil)", inserted, err)
	}
	if _, ok, err := g.graph.Policy.Get(ctx, "storage.system"); err != nil || ok {
		t.Fatalf("storage.system was unexpectedly seeded: ok=%v err=%v", ok, err)
	}
}

// TestSlice1_EmailPolicyFailsClosedWhenWhitelistMissingOrMalformed pins the R3
// emailed-address gate: BuildSlice1 supplies the explicit empty list ("allow
// all"), while a missing or malformed key is an error rather than an allow.
func TestSlice1_EmailPolicyFailsClosedWhenWhitelistMissingOrMalformed(t *testing.T) {
	ctx := context.Background()
	t.Run("missing", func(t *testing.T) {
		g := newRegistrationWiringGraph(t, nil)
		if _, err := g.db.ExecContext(ctx, `DELETE FROM system_settings WHERE key = ?`, policysettingsapi.KeyEmailDomainWhitelist); err != nil {
			t.Fatalf("remove seeded whitelist: %v", err)
		}
		if _, err := g.graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); !errors.Is(err, identityapi.ErrUnavailable) {
			t.Fatalf("Register with missing whitelist err = %v, want ErrUnavailable", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		g := newRegistrationWiringGraph(t, nil)
		if _, err := g.db.ExecContext(ctx, `UPDATE system_settings SET value_json = '"not-an-array"', revision = revision + 1 WHERE key = ?`, policysettingsapi.KeyEmailDomainWhitelist); err != nil {
			t.Fatalf("corrupt seeded whitelist: %v", err)
		}
		if _, err := g.graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); !errors.Is(err, identityapi.ErrUnavailable) {
			t.Fatalf("Register with malformed whitelist err = %v, want ErrUnavailable", err)
		}
	})
	t.Run("empty list allows", func(t *testing.T) {
		g := newRegistrationWiringGraph(t, nil)
		if _, err := g.graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
			t.Fatalf("Register with seeded empty whitelist: %v", err)
		}
	})
}
