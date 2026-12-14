package store

// The Module-over-a-real-database test lives beside the adapter rather than in
// the domain root, because guard G2 forbids the domain root from importing its
// own adapter: assembly/slice1.go is the only other place allowed to wire Module
// over *S, and it is not this capability's to edit. The import therefore points
// in the direction assembly already uses (assembly -> Module + store), and the
// database stays real.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

// newModuleOverSQL builds one Module whose Values port is the real adapter. The
// bundle starts from contracttest.Deps() so no api/deps.go port type is named
// outside module.go (guard G3); only its Values field is replaced, and the
// broadcast port stays nil: this test is about the table, not the KV hint.
func newModuleOverSQL(t *testing.T, s *S, now func() time.Time) *policysettings.Module {
	t.Helper()
	deps := contracttest.NewMemory().Deps()
	deps.Values = s
	deps.Version = nil
	deps.Now = now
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

	firstWrite := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	clock := firstWrite
	now := func() time.Time { return clock }
	instanceA := newModuleOverSQL(t, f.s, now)
	instanceB := newModuleOverSQL(t, f.s, now)

	// 1. A product switch written by A is read by B.
	if err := instanceA.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`)); err != nil {
		t.Fatalf("A set product switch: %v", err)
	}
	setting, ok, err := instanceB.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("B get product switch: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" {
		t.Fatalf("B row = %+v", setting)
	}
	if !setting.CreatedAt.Equal(firstWrite) || !setting.UpdatedAt.Equal(firstWrite) {
		t.Fatalf("B timestamps = %v / %v, want %v", setting.CreatedAt, setting.UpdatedAt, firstWrite)
	}

	// 2. The two storage keys of assembly's three-level fallback are writable
	// through Module — the first-round defect was that Set refused them — and each
	// instance reads the other's row.
	systemBucket := json.RawMessage(`{"bucket":"bashart-system","endpoint":"https://objects.example","cdn_base_url":"https://cdn.example"}`)
	profileBucket := json.RawMessage(`{"bucket":"avatar-bucket","endpoint":"","cdn_base_url":""}`)
	if err := instanceA.Set(ctx, "ops-1", "storage.system", systemBucket); err != nil {
		t.Fatalf("A set storage.system: %v", err)
	}
	if err := instanceB.Set(ctx, "ops-2", "storage.setting.avatar", profileBucket); err != nil {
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

	// 3. B rewrites A's row while the clock has moved: the real upsert keeps the
	// birth instant, takes the new actor and the new updated_at.
	clock = firstWrite.Add(2 * time.Hour)
	if err := instanceB.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`)); err != nil {
		t.Fatalf("B rewrite: %v", err)
	}
	setting, ok, err = instanceA.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("A get after B rewrite: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `false` || setting.UpdatedBy != "admin-2" {
		t.Fatalf("A row after B rewrite = %+v", setting)
	}
	if !setting.CreatedAt.Equal(firstWrite) {
		t.Fatalf("created_at = %v: the second instance moved the row's birth instant", setting.CreatedAt)
	}
	if !setting.UpdatedAt.Equal(clock) {
		t.Fatalf("updated_at = %v, want %v", setting.UpdatedAt, clock)
	}
	if n := f.countRows(t); n != 3 {
		t.Fatalf("rows = %d, want 3 (the three written keys, no upsert duplicate)", n)
	}
	raw, ok := f.rawRow(t, api.KeyAllowUserS3)
	if !ok {
		t.Fatalf("row %q disappeared", api.KeyAllowUserS3)
	}
	if raw.createdAt != firstWrite.Format(time.RFC3339Nano) {
		t.Fatalf("created_at column = %q, want %q", raw.createdAt, firstWrite.Format(time.RFC3339Nano))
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
		if err := instanceA.Set(ctx, "ops-1", bad, json.RawMessage(`{"bucket":"x"}`)); !errors.Is(err, api.ErrUnknownKey) {
			t.Fatalf("Set(%q) = %v, want ErrUnknownKey", bad, err)
		}
	}
	if after := f.countRows(t); after != before {
		t.Fatalf("rejected writes changed the table: rows %d -> %d", before, after)
	}

	// 5. The snapshot cap still holds over the real table: more than
	// MaxSnapshotKeys distinct keys is refused before the port is asked.
	over := make([]string, api.MaxSnapshotKeys+1)
	for i := range over {
		over[i] = fmt.Sprintf("unused_%03d", i)
	}
	if _, err := instanceB.Snapshot(ctx, over); !errors.Is(err, api.ErrInvalidKey) {
		t.Fatalf("Snapshot(%d keys) = %v, want ErrInvalidKey", len(over), err)
	}
	if after := f.countRows(t); after != before {
		t.Fatalf("a refused snapshot wrote rows: %d -> %d", before, after)
	}
}
