package store

// The Module-over-a-real-database tests live beside the adapter rather than in
// the domain root, because guard G2 forbids the domain root from importing its
// own adapter: assembly/slice1.go is the only other place allowed to wire Module
// over *S, and it is not this capability's to edit. The import therefore points
// in the direction assembly already uses (assembly -> Module + store), and the
// database stays real.
//
// The audit recorder here writes a real admin_audit_events row through the SAME
// transaction handle the store hands its callback. That lets a SQLite trigger on
// admin_audit_events prove the rollback the hooks rely on without importing the
// audit capability's implementation (cross-capability edges only reach its api).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	auditapi "bashart/backend/capability/audit/api"
	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	"bashart/backend/capability/policysettings/policy"
	"bashart/backend/foundation/tx"
)

// sqlAuditRecorder records one audit row inside the caller's transaction, using
// the same column layout as the real audit store. It deliberately has no
// in-memory fallback: if the insert fails, AppendTx fails and the caller's store
// must roll its own write back.
type sqlAuditRecorder struct {
	mu      sync.Mutex
	entries []auditapi.Entry
	fail    error
}

const auditInsertSQL = `INSERT INTO admin_audit_events
	(id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func (a *sqlAuditRecorder) Append(context.Context, auditapi.Entry) error {
	return errors.New("sqlAuditRecorder: Append without a transaction is not expected from policysettings")
}

func (a *sqlAuditRecorder) AppendTx(ctx context.Context, txn tx.Tx, entry auditapi.Entry) error {
	a.mu.Lock()
	fail := a.fail
	seq := len(a.entries) + 1
	a.mu.Unlock()
	if fail != nil {
		return fail
	}
	if txn == nil {
		return errors.New("sqlAuditRecorder: nil transaction")
	}
	id := entry.ID
	if id == "" {
		id = fmt.Sprintf("audit-%d", seq)
	}
	metadata := "{}"
	if entry.Metadata != nil {
		encoded, err := json.Marshal(entry.Metadata)
		if err != nil {
			return err
		}
		metadata = string(encoded)
	}
	createdAt := entry.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	}
	if _, err := txn.Exec(ctx, auditInsertSQL,
		id, entry.ActorUserID, entry.Action, entry.TargetType, entry.TargetID,
		entry.Summary, metadata, createdAt.Format("2006-01-02T15:04:05.000000000Z07:00"),
		entry.Reason, entry.RequestID, entry.TraceID); err != nil {
		return err
	}
	a.mu.Lock()
	a.entries = append(a.entries, entry)
	a.mu.Unlock()
	return nil
}

func (a *sqlAuditRecorder) Query(context.Context, auditapi.Filter) ([]auditapi.Entry, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditapi.Entry, len(a.entries))
	copy(out, a.entries)
	return out, int64(len(out)), nil
}

func (a *sqlAuditRecorder) Entries() []auditapi.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditapi.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// newModuleOverSQL builds one Module whose Values port is the real adapter and
// whose audit recorder writes real rows on the same transaction. Deps starts
// from contracttest.Deps() so no api/deps.go port type is named outside
// module.go (guard G3); only its fields are replaced.
func newModuleOverSQL(t *testing.T, s *S, now func() time.Time, audit auditapi.Recorder) *policysettings.Module {
	t.Helper()
	deps := contracttest.NewMemory().Deps()
	deps.Values = s
	deps.Now = now
	deps.Audit = audit
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new module over the real store: %v", err)
	}
	return module
}

// TestSQLiteModule_TwoInstancesOverOneDatabaseShareEveryWrite is the multi
// instance proof at the real table: two Modules are built over the SAME *S and
// the SAME *sql.DB, and whichever one writes, the other reads the committed row
// on its next call. Nothing is cached in either Module, so there is no
// invalidation involved — the table is the authority.
func TestSQLiteModule_TwoInstancesOverOneDatabaseShareEveryWrite(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}

	firstWrite := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	clock := firstWrite
	now := func() time.Time { return clock }
	instanceA := newModuleOverSQL(t, f.s, now, audit)
	instanceB := newModuleOverSQL(t, f.s, now, audit)

	// 1. A product switch written by A is read by B.
	if _, err := instanceA.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("A set product switch: %v", err)
	}
	setting, ok, err := instanceB.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("B get product switch: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" || setting.Revision != 1 {
		t.Fatalf("B row = %+v", setting)
	}
	if !setting.CreatedAt.Equal(firstWrite) || !setting.UpdatedAt.Equal(firstWrite) {
		t.Fatalf("B timestamps = %v / %v, want %v", setting.CreatedAt, setting.UpdatedAt, firstWrite)
	}

	// 2. The two storage keys of assembly's three-level fallback are writable
	// through Module and each instance reads the other's row.
	systemBucket := json.RawMessage(`{"bucket":"bashart-system","endpoint":"https://objects.example","cdn_base_url":"https://cdn.example"}`)
	profileBucket := json.RawMessage(`{"bucket":"avatar-bucket","endpoint":"","cdn_base_url":""}`)
	if _, err := instanceA.Set(ctx, "ops-1", "storage.system", systemBucket, 0); err != nil {
		t.Fatalf("A set storage.system: %v", err)
	}
	if _, err := instanceB.Set(ctx, "ops-2", "storage.setting.avatar", profileBucket, 0); err != nil {
		t.Fatalf("B set storage.setting.avatar: %v", err)
	}
	setting, ok, err = instanceB.Get(ctx, "storage.system")
	if err != nil || !ok {
		t.Fatalf("B get storage.system: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != string(systemBucket) || setting.UpdatedBy != "ops-1" {
		t.Fatalf("B storage.system row = %+v", setting)
	}
	setting, ok, err = instanceA.Get(ctx, "storage.setting.avatar")
	if err != nil || !ok {
		t.Fatalf("A get storage.setting.avatar: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != string(profileBucket) || setting.UpdatedBy != "ops-2" {
		t.Fatalf("A storage.setting.avatar row = %+v", setting)
	}
	snapshot, err := instanceB.Snapshot(ctx, []string{"storage.system", "storage.setting.avatar", api.KeyAllowUserS3})
	if err != nil {
		t.Fatalf("B snapshot: %v", err)
	}
	if len(snapshot.Values) != 3 {
		t.Fatalf("B snapshot = %v, want the three written keys", snapshot.Values)
	}
	if string(snapshot.Values["storage.system"]) != string(systemBucket) {
		t.Fatalf("B snapshot storage.system = %s", snapshot.Values["storage.system"])
	}

	// 3. B rewrites A's row at the revision it read: the CAS succeeds, the birth
	// instant stays, and the revision advances.
	clock = firstWrite.Add(2 * time.Hour)
	rewritten, err := instanceB.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1)
	if err != nil {
		t.Fatalf("B rewrite: %v", err)
	}
	if rewritten.Revision != 2 {
		t.Fatalf("B rewrite revision = %d, want 2", rewritten.Revision)
	}
	setting, ok, err = instanceA.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("A get after B rewrite: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `false` || setting.UpdatedBy != "admin-2" || setting.Revision != 2 {
		t.Fatalf("A row after B rewrite = %+v", setting)
	}
	if !setting.CreatedAt.Equal(firstWrite) {
		t.Fatalf("created_at = %v: the second instance moved the row's birth instant", setting.CreatedAt)
	}
	if !setting.UpdatedAt.Equal(clock) {
		t.Fatalf("updated_at = %v, want %v", setting.UpdatedAt, clock)
	}
	if n := f.countRows(t); n != 3 {
		t.Fatalf("rows = %d, want 3 (the three written keys, no duplicate)", n)
	}
	raw, ok := f.rawRow(t, api.KeyAllowUserS3)
	if !ok {
		t.Fatalf("row %q disappeared", api.KeyAllowUserS3)
	}
	if raw.createdAt != firstWrite.Format(time.RFC3339Nano) || raw.revision != 2 {
		t.Fatalf("raw row = %+v", raw)
	}

	// 4. Fail-closed writes never reach the table, even through a Module that has
	// already written the well-formed neighbours.
	before := f.countRows(t)
	for _, bad := range []string{
		"storage.setting.",
		"storage.setting.Avatar",
		"storage.setting.a..b",
		"storage.setting." + strings.Repeat("a", 65),
		"storage.system.prod",
		"no_such_switch",
	} {
		if _, err := instanceA.Set(ctx, "ops-1", bad, json.RawMessage(`{"bucket":"x"}`), 0); !errors.Is(err, api.ErrUnknownKey) {
			t.Fatalf("Set(%q) = %v, want ErrUnknownKey", bad, err)
		}
	}
	if after := f.countRows(t); after != before {
		t.Fatalf("rejected writes changed the table: rows %d -> %d", before, after)
	}

	// 5. A stale revision through the Module is reported as ErrRevisionConflict
	// and changes neither the value nor the audit ledger.
	before = f.countRows(t)
	beforeAudit := len(audit.Entries())
	if _, err := instanceA.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale Set = %v, want ErrRevisionConflict", err)
	}
	if after := f.countRows(t); after != before {
		t.Fatalf("stale write changed rows: %d -> %d", before, after)
	}
	if got := len(audit.Entries()); got != beforeAudit {
		t.Fatalf("stale write appended an audit row: %d -> %d", beforeAudit, got)
	}

	// 6. The snapshot cap still holds over the real table.
	over := make([]string, api.MaxSnapshotKeys+1)
	for i := range over {
		over[i] = fmt.Sprintf("unused_%03d", i)
	}
	if _, err := instanceB.Snapshot(ctx, over); !errors.Is(err, api.ErrInvalidKey) {
		t.Fatalf("Snapshot(%d keys) = %v, want ErrInvalidKey", len(over), err)
	}
}

// TestPolicysettingsSet_WritesAudit: a successful Set writes exactly one audit
// row in the same transaction, with actor, action, target and the new revision.
func TestPolicysettingsSet_WritesAudit(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	setting, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if setting.Revision != 1 {
		t.Fatalf("revision = %d, want 1", setting.Revision)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want exactly 1", len(entries))
	}
	entry := entries[0]
	if entry.Action != "policysettings.set" || entry.ActorUserID != "admin-1" ||
		entry.TargetType != "system_setting" || entry.TargetID != api.KeyAllowUserS3 {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.Summary != "set allow_user_s3 revision 1" {
		t.Fatalf("summary = %q", entry.Summary)
	}
	if entry.Metadata["key"] != api.KeyAllowUserS3 || entry.Metadata["revision"] != "1" || len(entry.Metadata) != 2 {
		t.Fatalf("metadata = %v", entry.Metadata)
	}

	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_audit_events`).Scan(&count); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("audit table rows = %d, want 1", count)
	}
	var storedSummary, storedTarget string
	if err := f.db.QueryRowContext(ctx, `SELECT summary, target_id FROM admin_audit_events`).Scan(&storedSummary, &storedTarget); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if storedSummary != entry.Summary || storedTarget != api.KeyAllowUserS3 {
		t.Fatalf("stored audit row = %q / %q", storedSummary, storedTarget)
	}
}

// TestPolicysettingsSet_AuditRecordsNoValue: the audit entry names the key and
// revision only. A storage value (which can carry an endpoint URL) must never
// appear in the summary or metadata.
func TestPolicysettingsSet_AuditRecordsNoValue(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	secretValue := `{"bucket":"private-bucket","endpoint":"https://user:pass@objects.example/secret?token=abc123"}`
	if _, err := module.Set(ctx, "ops-1", "storage.system", json.RawMessage(secretValue), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	for _, needle := range []string{"private-bucket", "objects.example", "user:pass", "token=abc123", secretValue} {
		if strings.Contains(entry.Summary, needle) {
			t.Fatalf("summary leaked the setting value %q: %q", needle, entry.Summary)
		}
		for k, v := range entry.Metadata {
			if strings.Contains(v, needle) || k == "value" || k == "value_json" {
				t.Fatalf("metadata leaked the setting value %q: %v", needle, entry.Metadata)
			}
		}
	}
	if len(entry.Metadata) != 2 {
		t.Fatalf("metadata = %v, want only key and revision", entry.Metadata)
	}
	var leaked int
	if err := f.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM admin_audit_events WHERE summary LIKE '%private-bucket%' OR metadata_json LIKE '%private-bucket%'`).Scan(&leaked); err != nil {
		t.Fatalf("scan audit for leak: %v", err)
	}
	if leaked != 0 {
		t.Fatalf("raw setting value reached the audit table")
	}
}

// TestPolicysettingsSet_AuditFailureRollsBack uses a real SQLite trigger to make
// the audit INSERT fail: a create must leave no row and an update must leave the
// old value and revision untouched.
func TestPolicysettingsSet_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	// Seed an existing row directly through the store so the audit table starts
	// empty: the two failing writes below must be the only audit attempts.
	f.create(t, api.Setting{
		Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-1",
		CreatedAt: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
	})
	if _, err := f.db.ExecContext(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	// Create path: the value row must not survive.
	if _, err := module.Set(ctx, "ops-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("create with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	if n := f.countKey(t, api.KeyAutoRefundEnabled); n != 0 {
		t.Fatalf("audit failure committed the new row (%d rows)", n)
	}

	// Update path: value, updated_by, updated_at and revision must be unchanged.
	if _, err := module.Set(ctx, "ops-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("update with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	got, ok, err := f.s.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("get after rollback: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != `true` || got.UpdatedBy != "ops-1" || got.Revision != 1 {
		t.Fatalf("rolled-back update leaked: %+v", got)
	}
	if n := f.countKey(t, api.KeyAllowUserS3); n != 1 {
		t.Fatalf("rows for the updated key = %d, want 1", n)
	}

	// A rejected write wrote nothing to the audit ledger either.
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_audit_events`).Scan(&count); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("audit table rows = %d, want 0 after trigger failures", count)
	}

	// Dropping the trigger lets the same write succeed, proving the failure was
	// the audit insert and not a broken store.
	if _, err := f.db.ExecContext(ctx, `DROP TRIGGER audit_fail`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := module.Set(ctx, "ops-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1); err != nil {
		t.Fatalf("set after trigger dropped: %v", err)
	}
}

// TestSeedDefaults_SeedsOnlyCatalogDefaults checks that exactly the nine
// catalogue rows with defaults are inserted, storage.* stays absent and the
// seeded values match the lead's rulings (auto_refund false; whitelist [] =
// unrestricted).
func TestSeedDefaults_SeedsOnlyCatalogDefaults(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("seed defaults: %v", err)
	}
	if inserted != 15 {
		t.Fatalf("inserted = %d, want 15", inserted)
	}
	want := map[string]string{
		api.KeyAutoRefundEnabled:       `false`,
		api.KeyEmailDomainWhitelist:    `[]`,
		api.KeyAllowUserS3:             `false`,
		api.KeySMSEmailRegistration:    `false`,
		api.KeyWorkbenchEnabled:        `false`,
		api.KeyRequireEmailOnRegister:  `false`,
		api.KeyVerificationCodeEnabled: `false`,
		api.KeyLoginMode:               `"modal"`,
		api.KeyAgreementTitle:          `""`,
		api.KeyAgreementContent:        `""`,
		api.KeyLinuxDOEnabled:          `false`,
	}
	if got := f.countRows(t); got != 15 {
		t.Fatalf("rows = %d, want 15", got)
	}
	for key, value := range want {
		got, ok, err := f.s.Get(ctx, key)
		if err != nil || !ok {
			t.Fatalf("seeded key %q: ok=%v err=%v", key, ok, err)
		}
		if string(got.Value) != value || got.Revision != 1 || got.UpdatedBy != "system:seed" {
			t.Fatalf("seeded row %q = %+v, want value %s at revision 1 by system:seed", key, got, value)
		}
	}
	for _, key := range []string{
		api.KeyFeatureAvailability, api.KeyDrawingEngine,
		api.KeyResponseInterception,
	} {
		got, ok, err := f.s.Get(ctx, key)
		if err != nil || !ok {
			t.Fatalf("seeded new key %q: ok=%v err=%v", key, ok, err)
		}
		if got.Revision != 1 || got.UpdatedBy != "system:seed" {
			t.Fatalf("seeded row %q = %+v", key, got)
		}
	}
	runtimePolicy, ok, err := f.s.Get(ctx, api.KeyRuntimePolicy)
	if err != nil || !ok {
		t.Fatalf("runtime_policy must be seeded: ok=%v err=%v", ok, err)
	}
	if string(runtimePolicy.Value) != `{"resource":{},"storage":{},"task":{},"request":{}}` ||
		runtimePolicy.Revision != 1 || runtimePolicy.UpdatedBy != "system:seed" {
		t.Fatalf("seeded runtime_policy = %+v, want four empty groups at revision 1 by system:seed", runtimePolicy)
	}
	for _, storageKey := range []string{"storage.system", "storage.setting.avatar"} {
		if _, ok, _ := f.s.Get(ctx, storageKey); ok {
			t.Fatalf("storage key %q was seeded; it must stay unconfigured", storageKey)
		}
	}
	if len(audit.Entries()) != 0 {
		t.Fatalf("seed wrote %d audit rows; seeding is not an operator action", len(audit.Entries()))
	}

	again, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if again != 0 {
		t.Fatalf("second seed inserted %d rows, want 0", again)
	}
}

// TestSeedDefaults_IsIdempotentAndDoesNotOverwrite: an admin value survives a
// later SeedDefaults run and keeps its revision.
func TestSeedDefaults_IsIdempotentAndDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	clock := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	module := newModuleOverSQL(t, f.s, func() time.Time { return clock }, audit)

	if _, err := module.SeedDefaults(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := module.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 1); err != nil {
		t.Fatalf("admin set: %v", err)
	}
	adminWrittenAt := clock
	clock = clock.Add(24 * time.Hour)
	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("second seed inserted %d rows, want 0", inserted)
	}
	got, ok, err := f.s.Get(ctx, api.KeyAutoRefundEnabled)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != `true` || got.UpdatedBy != "admin-1" || got.Revision != 2 {
		t.Fatalf("seed overwrote the admin value: %+v", got)
	}
	if !got.UpdatedAt.Equal(adminWrittenAt) {
		t.Fatalf("updated_at = %v, want the admin write's instant %v", got.UpdatedAt, adminWrittenAt)
	}
	if len(audit.Entries()) != 1 {
		t.Fatalf("audit entries = %d, want 1 (the admin Set only)", len(audit.Entries()))
	}
}

// TestSQLiteModule_LinuxDOConfigPreservesStoredSecret: the real table round-trip
// of the A4 contract. A save without client_secret keeps the secret already
// stored in system_settings, a non-empty secret replaces it, and the projection
// (what the admin surface may show) only reports whether one is configured.
func TestSQLiteModule_LinuxDOConfigPreservesStoredSecret(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	const base = `"client_auth_method":"client_secret_basic","client_id":"cid-1",` +
		`"authorization_url":"https://connect.linux.do/oauth2/authorize",` +
		`"token_url":"https://connect.linux.do/oauth2/token",` +
		`"user_info_url":"https://connect.linux.do/api/user",` +
		`"redirect_url":"https://app.example.com/identity/oauth/linuxdo/callback","scopes":"read"`

	created, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+base+`,"client_secret":"stored-secret"}`), 0)
	if err != nil || created.Revision != 1 {
		t.Fatalf("create linuxdo config = (%+v, %v), want revision 1", created, err)
	}

	// The form saves back what it read: no secret field, edited client id.
	updated, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+base+`,"client_id":"cid-2"}`), created.Revision)
	if err != nil || updated.Revision != 2 {
		t.Fatalf("update without secret = (%+v, %v), want revision 2", updated, err)
	}
	stored, ok, err := f.s.Get(ctx, api.KeyLinuxDOConfig)
	if err != nil || !ok {
		t.Fatalf("read linuxdo_oauth row: ok=%v err=%v", ok, err)
	}
	var fields map[string]any
	if err := json.Unmarshal(stored.Value, &fields); err != nil {
		t.Fatalf("decode stored row: %v", err)
	}
	if fields["client_secret"] != "stored-secret" || fields["client_id"] != "cid-2" {
		t.Fatalf("stored linuxdo_oauth = %v, want stored-secret kept and cid-2 applied", fields)
	}
	if stored.Revision != 2 {
		t.Fatalf("stored revision = %d, want 2", stored.Revision)
	}

	projected, err := module.LinuxDOConfig(ctx)
	if err != nil || !projected.HasClientSecret || projected.ClientID != "cid-2" || projected.ClientAuthMethod != "client_secret_basic" {
		t.Fatalf("projection = (%+v, %v)", projected, err)
	}

	// A non-empty submitted secret replaces the stored one at the next revision.
	replaced, err := module.Set(ctx, "admin-3", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+base+`,"client_secret":"rotated-secret"}`), updated.Revision)
	if err != nil || replaced.Revision != 3 {
		t.Fatalf("replace secret = (%+v, %v), want revision 3", replaced, err)
	}
	stored, _, _ = f.s.Get(ctx, api.KeyLinuxDOConfig)
	fields = nil
	if err := json.Unmarshal(stored.Value, &fields); err != nil {
		t.Fatalf("decode replaced row: %v", err)
	}
	if fields["client_secret"] != "rotated-secret" {
		t.Fatalf("stored secret after rotation = %v, want rotated-secret", fields["client_secret"])
	}

	// The stored value is on disk by design (encryption port is out of scope);
	// the audit trail must still carry key and revision only.
	if len(audit.Entries()) != 3 {
		t.Fatalf("audit entries = %d, want 3", len(audit.Entries()))
	}
	for _, entry := range audit.Entries() {
		encoded, _ := json.Marshal(entry)
		if strings.Contains(string(encoded), "stored-secret") || strings.Contains(string(encoded), "rotated-secret") {
			t.Fatalf("audit row leaked the client secret: %s", encoded)
		}
	}
}

// TestSQLiteModule_QuotaPolicyDefaultSaveReadReset exercises the typed
// storage.quota_policy axis over the real table: absent row serves the default
// at revision 0, a save round-trips the normalized document, a stale CAS is
// refused, an out-of-range document is rejected, and reset restores the default.
func TestSQLiteModule_QuotaPolicyDefaultSaveReadReset(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	audit := &sqlAuditRecorder{}
	now := func() time.Time { return time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC) }
	module := newModuleOverSQL(t, f.s, now, audit)

	// 1. Absent row: built-in default at revision 0.
	got, rev, err := module.GetStorageQuotaPolicy(ctx)
	if err != nil {
		t.Fatalf("get absent policy: %v", err)
	}
	if rev != 0 {
		t.Fatalf("revision = %d, want 0", rev)
	}
	if got.DefaultBaseBytes != policy.DefaultQuotaBaseBytes || got.GracePeriodDays != policy.DefaultQuotaGracePeriodDays ||
		got.DailyUploadBytes != policy.DefaultQuotaDailyUploadBytes || got.MaxUserBytes != policy.DefaultQuotaMaxUserBytes {
		t.Fatalf("absent default = %+v", got)
	}

	// 2. Save one plan tier and one per-user override; read back normalized.
	base := int64(30 << 30)
	overrideBase := int64(40 << 30)
	saved := api.StorageQuotaPolicy{
		DefaultBaseBytes: base,
		GracePeriodDays: 14,
		DailyUploadBytes: 25 << 30,
		MaxUploadBytes:   40 << 20,
		MaxUserBytes:     1 << 50,
		Plans:            []api.QuotaPlanCapacity{{PlanCode: "pro", BaseBytes: 50 << 30}},
		Overrides:        []api.QuotaUserOverride{{UserID: "u1", BaseBytes: &overrideBase}},
	}
	normalized, rev, err := module.SaveStorageQuotaPolicy(ctx, "admin-1", saved, 0)
	if err != nil {
		t.Fatalf("save policy: %v", err)
	}
	if rev != 1 {
		t.Fatalf("save revision = %d, want 1", rev)
	}
	if normalized.DefaultBaseBytes != base || len(normalized.Plans) != 1 || normalized.Plans[0].PlanCode != "pro" {
		t.Fatalf("normalized = %+v", normalized)
	}
	got, rev, err = module.GetStorageQuotaPolicy(ctx)
	if err != nil {
		t.Fatalf("get after save: %v", err)
	}
	if rev != 1 {
		t.Fatalf("read revision = %d, want 1", rev)
	}
	if len(got.Overrides) != 1 || got.Overrides[0].BaseBytes == nil || *got.Overrides[0].BaseBytes != overrideBase {
		t.Fatalf("override read back = %+v", got.Overrides)
	}

	// 3. A second save advances the revision; a stale expected revision conflicts.
	if _, rev, err = module.SaveStorageQuotaPolicy(ctx, "admin-1", saved, 1); err != nil {
		t.Fatalf("second save: %v", err)
	}
	if rev != 2 {
		t.Fatalf("second revision = %d, want 2", rev)
	}
	if _, _, err := module.SaveStorageQuotaPolicy(ctx, "admin-1", saved, 1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale CAS = %v, want ErrRevisionConflict", err)
	}

	// 4. An out-of-range document is rejected before it reaches the table.
	bad := saved
	bad.DefaultBaseBytes = -1
	if _, _, err := module.SaveStorageQuotaPolicy(ctx, "admin-1", bad, 2); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("invalid document = %v, want ErrInvalidValue", err)
	}

	// 5. Reset restores the built-in default under CAS.
	defaultPolicy, rev, err := module.ResetStorageQuotaPolicy(ctx, "admin-1", 2)
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if rev != 3 {
		t.Fatalf("reset revision = %d, want 3", rev)
	}
	got, _, err = module.GetStorageQuotaPolicy(ctx)
	if err != nil {
		t.Fatalf("get after reset: %v", err)
	}
	if got.DefaultBaseBytes != policy.DefaultQuotaBaseBytes || got.GracePeriodDays != policy.DefaultQuotaGracePeriodDays {
		t.Fatalf("after reset = %+v", got)
	}
	if defaultPolicy.DefaultBaseBytes != policy.DefaultQuotaBaseBytes {
		t.Fatalf("reset return = %+v", defaultPolicy)
	}
}
