package assembly_test

import (
	"context"
	"errors"
	"math/big"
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

// TestSlice1_GovernanceAuditWiredThroughRealGraph closes the T4.3 coverage gap:
// the ordinary SQLite assembly suite (not only pg_live) must prove that admin
// writes reach the real audit module through the composition root. A trigger
// that rejects the audit INSERT must roll the business write back as well.
func TestSlice1_GovernanceAuditWiredThroughRealGraph(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	countAudit := func(where string, args ...any) int {
		t.Helper()
		var n int
		if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_audit_events WHERE `+where, args...).Scan(&n); err != nil {
			t.Fatalf("count audit (%s): %v", where, err)
		}
		return n
	}

	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "wired grant"); err != nil {
		t.Fatalf("admin grant: %v", err)
	}
	if got := countAudit(`action = ? AND target_id = ?`, "billing.admin_grant", g.user.UserID); got != 1 {
		t.Fatalf("billing.admin_grant audit rows = %d, want 1", got)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("account after grant = (%+v, err=%v), want available 1000", account, err)
	}

	// The settings write goes through the real policy module and its audit hook.
	setting, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyWorkbenchEnabled)
	if err != nil || !ok {
		t.Fatalf("seeded workbench.enabled: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyWorkbenchEnabled, []byte(`true`), setting.Revision); err != nil {
		t.Fatalf("policy set: %v", err)
	}
	if got := countAudit(`action = ? AND target_id = ?`, "policysettings.set", policysettingsapi.KeyWorkbenchEnabled); got != 1 {
		t.Fatalf("policysettings.set audit rows = %d, want 1", got)
	}

	// Reject the audit insert: the grant's money movement and the audit row
	// must both vanish, while earlier committed rows stay untouched.
	beforeAudit := countAudit(`1 = 1`)
	if _, err := g.db.ExecContext(ctx, `CREATE TRIGGER fail_audit_wire BEFORE INSERT ON admin_audit_events BEGIN SELECT RAISE(ABORT, 'audit down'); END`); err != nil {
		t.Fatalf("install audit failure trigger: %v", err)
	}
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(500), "must roll back"); err == nil {
		t.Fatal("AdminGrant succeeded although the audit INSERT failed")
	}
	if got := countAudit(`1 = 1`); got != beforeAudit {
		t.Fatalf("audit rows after failed grant = %d, want unchanged %d", got, beforeAudit)
	}
	account, err = g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("account after failed grant = (%+v, err=%v), want unchanged 1000", account, err)
	}
}
