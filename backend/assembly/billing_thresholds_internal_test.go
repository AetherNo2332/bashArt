package assembly

// Internal test for the billing thresholds resolver: the auto-refund switch
// comes from the policysettings table (not from the environment), and a
// missing, malformed or false value fails closed to AutoRefundDisabled=true
// while the per-capability clock override still passes through.

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	policystore "bashart/backend/capability/policysettings/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func newPolicyModuleForThresholds(t *testing.T) (*policysettings.Module, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "thresholds.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := policystore.New(policystore.Deps{
		DB: handle,
	})
	if err != nil {
		t.Fatalf("policy store: %v", err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	module, err := policysettings.New(policysettingsapi.Deps{Values: store, Now: func() time.Time { return now }, Audit: noopAuditSink{}})
	if err != nil {
		t.Fatalf("policy module: %v", err)
	}
	return module, db
}

func TestBillingThresholds_AutoRefundSwitchFailsClosed(t *testing.T) {
	ctx := context.Background()
	policy, db := newPolicyModuleForThresholds(t)
	resolver := billingThresholds(policy, nil)

	// The switch is missing: fail closed but keep the default clocks.
	missing := resolver("text")
	if !missing.AutoRefundDisabled {
		t.Fatalf("missing switch = %+v, want AutoRefundDisabled=true", missing)
	}
	if missing.AutoRefundCutoff != billingapi.AutoRefundRunningCutoff || missing.ReviewStaleAfter != billingapi.BillingReviewStaleAfter {
		t.Fatalf("missing switch lost the default clocks: %+v", missing)
	}

	// A malformed value (a JSON string, not a boolean) written by something
	// else also fails closed on the read side.
	if _, err := db.ExecContext(ctx, `INSERT INTO system_settings (key, value_json, updated_by, created_at, updated_at, revision)
		VALUES (?, ?, 'raw', '2026-12-15T09:00:00Z', '2026-12-15T09:00:00Z', 1)`, policysettingsapi.KeyAutoRefundEnabled, `"yes"`); err != nil {
		t.Fatalf("insert malformed row: %v", err)
	}
	if got := resolver("text"); !got.AutoRefundDisabled {
		t.Fatalf("malformed switch = %+v, want AutoRefundDisabled=true", got)
	}

	// Explicitly enabled: the switch opens and the override clock passes through.
	if _, err := policy.Set(ctx, "admin-1", policysettingsapi.KeyAutoRefundEnabled, json.RawMessage(`true`), 1); err != nil {
		t.Fatalf("set true: %v", err)
	}
	override := func(string) billingapi.Thresholds {
		return billingapi.Thresholds{AutoRefundCutoff: 7 * time.Minute}
	}
	enabled := billingThresholds(policy, override)("video")
	if enabled.AutoRefundDisabled {
		t.Fatalf("enabled switch = %+v, want AutoRefundDisabled=false", enabled)
	}
	if enabled.AutoRefundCutoff != 7*time.Minute {
		t.Fatalf("override clock lost: %+v", enabled)
	}
	if enabled.ReviewStaleAfter != billingapi.BillingReviewStaleAfter {
		t.Fatalf("default patrol clock lost: %+v", enabled)
	}

	// Explicitly disabled: the switch closes again.
	if _, err := policy.Set(ctx, "admin-1", policysettingsapi.KeyAutoRefundEnabled, json.RawMessage(`false`), 2); err != nil {
		t.Fatalf("set false: %v", err)
	}
	if got := resolver("text"); !got.AutoRefundDisabled {
		t.Fatalf("disabled switch = %+v, want AutoRefundDisabled=true", got)
	}

	// A nil policy is fail-closed too.
	if got := billingThresholds(nil, nil)("text"); !got.AutoRefundDisabled {
		t.Fatalf("nil policy = %+v, want AutoRefundDisabled=true", got)
	}
}
