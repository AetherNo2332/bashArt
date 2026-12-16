package store

// Real-database tests of the system_settings adapter.
//
// store_test.go drives this package through a fake DB: it proves which statements
// the adapter builds, which is worth having. It cannot prove that those
// statements run: a rebind that keeps `?`, an IN list of the wrong arity, a
// TEXT-affinity surprise or an upsert whose conflict target does not exist all
// pass a fake and fail on an engine. These tests therefore open SQLite, apply the
// migrations the production schema comes from, and assert through the same
// WrapSQL + Dialect wiring assembly/ uses.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/store/internal/query"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

// sqlFixture is one migrated database plus the adapter over it.
type sqlFixture struct {
	db *sql.DB
	s  *S
}

// newSQLFixture opens the in-memory schema, applies every embedded migration and
// builds the adapter exactly as assembly does.
//
// SetMaxOpenConns(1) is required, not tuning: modernc's ":memory:" database is
// per-connection, so the migrated connection must be the only one the pool hands
// out or later queries would see an empty schema.
func newSQLFixture(t *testing.T) *sqlFixture {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	s, err := New(Deps{DB: WrapSQL(db, SQLite), Dialect: SQLite})
	if err != nil {
		t.Fatalf("new store over sqlite: %v", err)
	}
	return &sqlFixture{db: db, s: s}
}

// countKey returns how many rows carry key, read straight from the engine so an
// adapter-side miscount cannot hide a duplicate.
func (f *sqlFixture) countKey(t *testing.T, key string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM system_settings WHERE key = ?`, key).Scan(&n); err != nil {
		t.Fatalf("count rows for %q: %v", key, err)
	}
	return n
}

// countRows returns the whole table's row count.
func (f *sqlFixture) countRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM system_settings`).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// rawRow is one row as the engine stores it, before scanSetting decodes it.
type rawRow struct {
	valueJSON string
	updatedBy string
	createdAt string
	updatedAt string
	revision  int64
}

// rawRow reads one row without going through the adapter, so the assertions on
// created_at / updated_at cannot be satisfied by a decoder that normalises the
// very value under test.
func (f *sqlFixture) rawRow(t *testing.T, key string) (rawRow, bool) {
	t.Helper()
	var row rawRow
	err := f.db.QueryRowContext(context.Background(),
		`SELECT value_json, updated_by, created_at, updated_at, revision FROM system_settings WHERE key = ?`, key).
		Scan(&row.valueJSON, &row.updatedBy, &row.createdAt, &row.updatedAt, &row.revision)
	if errors.Is(err, sql.ErrNoRows) {
		return rawRow{}, false
	}
	if err != nil {
		t.Fatalf("read raw row %q: %v", key, err)
	}
	return row, true
}

// create is the test shorthand for a first write (expected_revision=0).
func (f *sqlFixture) create(t *testing.T, setting api.Setting) api.Setting {
	t.Helper()
	got, err := f.s.Set(context.Background(), setting, 0, nil)
	if err != nil {
		t.Fatalf("create %q: %v", setting.Key, err)
	}
	return got
}

// update is the test shorthand for a CAS write at the given revision.
func (f *sqlFixture) update(t *testing.T, setting api.Setting, expected int64) api.Setting {
	t.Helper()
	got, err := f.s.Set(context.Background(), setting, expected, nil)
	if err != nil {
		t.Fatalf("update %q at %d: %v", setting.Key, expected, err)
	}
	return got
}

// TestSQLiteStore_GetReturnsTheStoredRowAndAbsenceForAMissingKey covers the read
// path against the engine: the row comes back decoded with its revision, a
// missing key is absence (not an error, not a zero value), and the WHERE clause
// matches the key exactly rather than by prefix or by LIKE.
func TestSQLiteStore_GetReturnsTheStoredRowAndAbsenceForAMissingKey(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	// Two keys that differ only by their last character, plus a product switch
	// whose JSON is a bare boolean: a prefix or LIKE match would return the wrong
	// row, and a driver that normalised booleans would turn false into "0".
	seed := []api.Setting{
		{Key: "storage.setting.a", Value: json.RawMessage(`{"bucket":"bucket-a"}`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at},
		{Key: "storage.setting.ab", Value: json.RawMessage(`{"bucket":"bucket-ab"}`), UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at},
		{Key: api.KeyAllowUserS3, Value: json.RawMessage(`false`), UpdatedBy: "ops-3", CreatedAt: at, UpdatedAt: at},
	}
	for _, setting := range seed {
		f.create(t, setting)
	}

	for _, want := range seed {
		got, ok, err := f.s.Get(ctx, want.Key)
		if err != nil {
			t.Fatalf("Get(%q): %v", want.Key, err)
		}
		if !ok {
			t.Fatalf("Get(%q): row written by Set is missing", want.Key)
		}
		if got.Key != want.Key {
			t.Fatalf("Get(%q) returned key %q", want.Key, got.Key)
		}
		if string(got.Value) != string(want.Value) {
			t.Fatalf("Get(%q).Value = %s, want %s", want.Key, got.Value, want.Value)
		}
		if got.UpdatedBy != want.UpdatedBy {
			t.Fatalf("Get(%q).UpdatedBy = %q, want %q", want.Key, got.UpdatedBy, want.UpdatedBy)
		}
		if got.Revision != 1 {
			t.Fatalf("Get(%q).Revision = %d, want 1 (the migration default)", want.Key, got.Revision)
		}
		if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
			t.Fatalf("Get(%q) timestamps = %v / %v, want %v", want.Key, got.CreatedAt, got.UpdatedAt, want.CreatedAt)
		}
	}

	for _, absent := range []string{"storage.setting.zzz", "storage.setting", "storage.settings"} {
		got, ok, err := f.s.Get(ctx, absent)
		if err != nil {
			t.Fatalf("Get(%q): %v", absent, err)
		}
		if ok {
			t.Fatalf("Get(%q) reported a row: %+v", absent, got)
		}
		if got.Key != "" || len(got.Value) != 0 || !got.CreatedAt.IsZero() || !got.UpdatedAt.IsZero() || got.Revision != 0 {
			t.Fatalf("Get(%q) returned a zero-is-not-absence value: %+v", absent, got)
		}
	}
}

// TestSQLiteStore_SetCreateThenUpdateAdvancesRevisionAndKeepsCreatedAt drives the
// revision CAS on a real engine: the first Set creates at revision 1, the second
// at expected 1 updates in place to revision 2, keeps the row's birth instant and
// overwrites everything else.
func TestSQLiteStore_SetCreateThenUpdateAdvancesRevisionAndKeepsCreatedAt(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	key := "storage.system"

	created := time.Date(2026, 12, 14, 9, 0, 0, 123456789, time.UTC)
	first := api.Setting{
		Key: key, Value: json.RawMessage(`{"bucket":"b1"}`), UpdatedBy: "ops-1",
		CreatedAt: created, UpdatedAt: created,
	}
	inserted := f.create(t, first)
	if inserted.Revision != 1 {
		t.Fatalf("revision after create = %d, want 1", inserted.Revision)
	}
	if n := f.countKey(t, key); n != 1 {
		t.Fatalf("rows for %q after insert = %d, want 1", key, n)
	}
	got, ok, err := f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("Get after insert: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != string(first.Value) || got.UpdatedBy != "ops-1" {
		t.Fatalf("row after insert = %+v", got)
	}
	if !got.CreatedAt.Equal(created) || !got.UpdatedAt.Equal(created) {
		t.Fatalf("timestamps after insert = %v / %v, want %v", got.CreatedAt, got.UpdatedAt, created)
	}

	// The second write carries a much later created_at on purpose, and a longer
	// value, so a partial overwrite leaves a detectable tail instead of a
	// coincidentally equal prefix.
	secondCreated := created.Add(48 * time.Hour)
	secondUpdated := created.Add(2 * time.Hour)
	secondValue := json.RawMessage(`{"bucket":"bucket-two","endpoint":"https://objects.example","cdn_base_url":"https://cdn.example"}`)
	second := api.Setting{
		Key:       key,
		Value:     secondValue,
		UpdatedBy: "ops-2",
		CreatedAt: secondCreated,
		UpdatedAt: secondUpdated,
	}
	updated := f.update(t, second, 1)
	if updated.Revision != 2 {
		t.Fatalf("revision after update = %d, want 2", updated.Revision)
	}
	if n := f.countKey(t, key); n != 1 {
		t.Fatalf("update inserted a second row: %d", n)
	}
	got, ok, err = f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("Get after update: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != string(second.Value) {
		t.Fatalf("value after update = %s, want %s", got.Value, second.Value)
	}
	if got.UpdatedBy != "ops-2" {
		t.Fatalf("updated_by after update = %q, want ops-2", got.UpdatedBy)
	}
	if !got.UpdatedAt.Equal(secondUpdated) {
		t.Fatalf("updated_at after update = %v, want %v", got.UpdatedAt, secondUpdated)
	}
	if !got.CreatedAt.Equal(created) {
		t.Fatalf("created_at moved to %v: the update must not rewrite the row's birth instant", got.CreatedAt)
	}
	if got.Revision != 2 {
		t.Fatalf("Get revision = %d, want 2", got.Revision)
	}

	raw, ok := f.rawRow(t, key)
	if !ok {
		t.Fatalf("row %q disappeared", key)
	}
	if raw.createdAt != created.Format(time.RFC3339Nano) {
		t.Fatalf("created_at column = %q, want %q", raw.createdAt, created.Format(time.RFC3339Nano))
	}
	if raw.updatedAt != secondUpdated.Format(time.RFC3339Nano) {
		t.Fatalf("updated_at column = %q, want %q", raw.updatedAt, secondUpdated.Format(time.RFC3339Nano))
	}
	if raw.updatedBy != "ops-2" || raw.valueJSON != string(second.Value) || raw.revision != 2 {
		t.Fatalf("raw row = %+v", raw)
	}
}

// TestSet_CreateRequiresAbsentRow: expected_revision=0 is create-only. A second
// create on the same key conflicts and leaves the row untouched.
func TestSet_CreateRequiresAbsentRow(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	f.create(t, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at})

	_, err := f.s.Set(ctx, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`false`), UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at}, 0, nil)
	if !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("create on existing row: err = %v, want ErrRevisionConflict", err)
	}
	got, ok, _ := f.s.Get(ctx, api.KeyAllowUserS3)
	if !ok || string(got.Value) != `true` || got.UpdatedBy != "ops-1" || got.Revision != 1 {
		t.Fatalf("conflicting create changed the row: %+v", got)
	}
	if n := f.countRows(t); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
}

// TestSet_StaleRevisionConflicts: a write carrying a revision other than the
// current one affects zero rows, reports ErrRevisionConflict and never runs the
// audit callback.
func TestSet_StaleRevisionConflicts(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	f.create(t, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at})
	f.update(t, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`false`), UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at}, 1)

	for _, stale := range []int64{1, 3, 99} {
		called := false
		_, err := f.s.Set(ctx, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-3", CreatedAt: at, UpdatedAt: at}, stale, func(tx.Tx) error {
			called = true
			return nil
		})
		if !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale revision %d: err = %v, want ErrRevisionConflict", stale, err)
		}
		if called {
			t.Fatalf("stale revision %d still ran the audit callback", stale)
		}
	}
	// A positive expected revision on an absent key is a conflict too.
	_, err := f.s.Set(ctx, api.Setting{Key: api.KeyAutoRefundEnabled, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at}, 1, nil)
	if !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("positive revision on absent row: err = %v, want ErrRevisionConflict", err)
	}
	got, _, _ := f.s.Get(ctx, api.KeyAllowUserS3)
	if string(got.Value) != `false` || got.Revision != 2 {
		t.Fatalf("stale writes changed the winner: %+v", got)
	}
}

// TestSet_RevisionIncrements walks one key through three accepted writes and
// verifies the revision advances monotonically 1 → 2 → 3 while the stored value
// follows the last accepted write.
func TestSet_RevisionIncrements(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	key := api.KeySMSEmailRegistration

	got := f.create(t, api.Setting{Key: key, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at})
	if got.Revision != 1 {
		t.Fatalf("create revision = %d", got.Revision)
	}
	for i, revision := range []int64{1, 2} {
		value := json.RawMessage(`false`)
		if i == 1 {
			value = json.RawMessage(`true`)
		}
		got = f.update(t, api.Setting{Key: key, Value: value, UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at.Add(time.Duration(i+1) * time.Minute)}, revision)
		if got.Revision != revision+1 {
			t.Fatalf("write at %d returned revision %d", revision, got.Revision)
		}
	}
	read, ok, err := f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if read.Revision != 3 || string(read.Value) != `true` {
		t.Fatalf("final row = %+v", read)
	}
}

// TestSet_ConcurrentRevisionConflict lets several writers read the same revision
// and race one conditional update on a real SQLite database: exactly one wins
// and advances the revision, every loser is ErrRevisionConflict and changes
// nothing.
func TestSet_ConcurrentRevisionConflict(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	key := api.KeyAutoRefundEnabled
	f.create(t, api.Setting{Key: key, Value: json.RawMessage(`false`), UpdatedBy: "seed", CreatedAt: at, UpdatedAt: at})

	const writers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			_, err := f.s.Set(ctx, api.Setting{
				Key: key, Value: json.RawMessage(`true`), UpdatedBy: fmt.Sprintf("worker-%d", worker),
				CreatedAt: at, UpdatedAt: at,
			}, 1, nil)
			results[worker] = err
		}(w)
	}
	close(start)
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, api.ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 || conflicts != writers-1 {
		t.Fatalf("successes=%d conflicts=%d, want 1 and %d", successes, conflicts, writers-1)
	}
	got, ok, err := f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Revision != 2 || string(got.Value) != `true` {
		t.Fatalf("final row = %+v, want revision 2 with the winner's value", got)
	}
}

// TestSQLiteStore_AuditCallbackFailureRollsBackTheWrite points a real SQLite
// transaction at a callback that fails: the value row must not exist afterwards
// (a create) or must keep its old value (an update).
func TestSQLiteStore_AuditCallbackFailureRollsBackTheWrite(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	boom := errors.New("trigger: audit insert failed")

	if _, err := f.s.Set(ctx, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at}, 0, func(tx.Tx) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("create rollback error = %v, want %v", err, boom)
	}
	if n := f.countRows(t); n != 0 {
		t.Fatalf("rows after failed create = %d, want 0", n)
	}

	f.create(t, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`true`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at})
	if _, err := f.s.Set(ctx, api.Setting{Key: api.KeyAllowUserS3, Value: json.RawMessage(`false`), UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at.Add(time.Hour)}, 1, func(tx.Tx) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("update rollback error = %v, want %v", err, boom)
	}
	got, ok, err := f.s.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != `true` || got.UpdatedBy != "ops-1" || got.Revision != 1 {
		t.Fatalf("rolled-back update leaked: %+v", got)
	}
}

// TestSQLiteStore_SeedIsIdempotentAndDoesNotOverwrite: Seed inserts a missing row
// at revision 1, a second Seed is a no-op, and an administrator value survives a
// later Seed.
func TestSQLiteStore_SeedIsIdempotentAndDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	seed := api.Setting{Key: api.KeyAutoRefundEnabled, Value: json.RawMessage(`false`), UpdatedBy: "system:seed", CreatedAt: at, UpdatedAt: at}

	inserted, err := f.s.Seed(ctx, seed)
	if err != nil || !inserted {
		t.Fatalf("first seed: inserted=%v err=%v", inserted, err)
	}
	inserted, err = f.s.Seed(ctx, seed)
	if err != nil || inserted {
		t.Fatalf("second seed: inserted=%v err=%v, want false", inserted, err)
	}
	got, ok, err := f.s.Get(ctx, api.KeyAutoRefundEnabled)
	if err != nil || !ok || string(got.Value) != `false` || got.Revision != 1 || got.UpdatedBy != "system:seed" {
		t.Fatalf("row after seed = %+v ok=%v err=%v", got, ok, err)
	}

	f.update(t, api.Setting{Key: api.KeyAutoRefundEnabled, Value: json.RawMessage(`true`), UpdatedBy: "admin-1", CreatedAt: at, UpdatedAt: at.Add(time.Minute)}, 1)
	inserted, err = f.s.Seed(ctx, seed)
	if err != nil || inserted {
		t.Fatalf("seed over admin value: inserted=%v err=%v", inserted, err)
	}
	got, _, _ = f.s.Get(ctx, api.KeyAutoRefundEnabled)
	if string(got.Value) != `true` || got.UpdatedBy != "admin-1" || got.Revision != 2 {
		t.Fatalf("seed overwrote the administrator value: %+v", got)
	}
}

// TestSQLiteStore_SnapshotReadsTheInList proves the IN (...) clause against the
// engine: full hits, partial hits, a single key, an empty list and a list at the
// contract's MaxSnapshotKeys cap.
func TestSQLiteStore_SnapshotReadsTheInList(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	seeded := []api.Setting{
		{Key: "storage.system", Value: json.RawMessage(`{"bucket":"system-bucket"}`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at},
		{Key: "storage.setting.avatar", Value: json.RawMessage(`{"bucket":"avatar-bucket"}`), UpdatedBy: "ops-1", CreatedAt: at, UpdatedAt: at},
		{Key: api.KeyAutoRefundEnabled, Value: json.RawMessage(`true`), UpdatedBy: "ops-2", CreatedAt: at, UpdatedAt: at},
	}
	for _, setting := range seeded {
		f.create(t, setting)
	}

	requested := []string{"storage.system", "storage.setting.avatar", api.KeyAutoRefundEnabled, api.KeyAllowUserS3}
	rows, err := f.s.Snapshot(ctx, requested)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %v, want the three configured keys", rows)
	}
	for _, want := range seeded {
		row, ok := rows[want.Key]
		if !ok {
			t.Fatalf("snapshot lost the configured key %q: %v", want.Key, rows)
		}
		if string(row.Value) != string(want.Value) || row.UpdatedBy != want.UpdatedBy || row.Revision != 1 {
			t.Fatalf("snapshot row %q = %+v", want.Key, row)
		}
	}
	if _, ok := rows[api.KeyAllowUserS3]; ok {
		t.Fatalf("key with no row is present in the snapshot: %v", rows)
	}

	single, err := f.s.Snapshot(ctx, []string{"storage.setting.avatar"})
	if err != nil {
		t.Fatalf("single-key snapshot: %v", err)
	}
	if len(single) != 1 || string(single["storage.setting.avatar"].Value) != `{"bucket":"avatar-bucket"}` {
		t.Fatalf("single-key snapshot = %v", single)
	}

	// One placeholder per requested key, so the cap is the widest IN the contract
	// can produce.
	capped := []string{"storage.system", api.KeyAutoRefundEnabled}
	for len(capped) < api.MaxSnapshotKeys {
		capped = append(capped, fmt.Sprintf("unused_%03d", len(capped)))
	}
	rows, err = f.s.Snapshot(ctx, capped)
	if err != nil {
		t.Fatalf("snapshot at the %d-key cap: %v", api.MaxSnapshotKeys, err)
	}
	if len(rows) != 2 {
		t.Fatalf("snapshot at the cap returned %d rows, want 2", len(rows))
	}

	for _, empty := range [][]string{nil, {}} {
		rows, err := f.s.Snapshot(ctx, empty)
		if err != nil {
			t.Fatalf("empty snapshot: %v", err)
		}
		if len(rows) != 0 {
			t.Fatalf("empty snapshot = %v", rows)
		}
	}
}

// TestSQLiteStore_ConcurrentReadersAlwaysSeeAWholeRow races readers against a
// sequence of accepted CAS updates: wherever a reader lands, the value it sees
// is one complete JSON document with the matching revision, never a torn row.
func TestSQLiteStore_ConcurrentReadersAlwaysSeeAWholeRow(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	key := api.KeyAutoRefundEnabled
	base := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	payload := func(worker, iteration int) string {
		return fmt.Sprintf(`{"worker":%d,"iteration":%d}`, worker, iteration)
	}
	canonical := func(raw []byte) (string, bool) {
		var decoded struct {
			Worker    int `json:"worker"`
			Iteration int `json:"iteration"`
		}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return "", false
		}
		return payload(decoded.Worker, decoded.Iteration), true
	}
	f.create(t, api.Setting{Key: key, Value: json.RawMessage(payload(-1, -1)), UpdatedBy: "seed", CreatedAt: base, UpdatedAt: base})

	const (
		writers        = 4
		iterations     = 5
		readers        = 4
		readsPerReader = 30
	)
	done := make(chan struct{})
	var readersWG sync.WaitGroup
	for r := 0; r < readers; r++ {
		readersWG.Add(1)
		go func(reader int) {
			defer readersWG.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				got, ok, err := f.s.Get(ctx, key)
				if err != nil {
					t.Errorf("reader %d get: %v", reader, err)
					return
				}
				if !ok {
					t.Errorf("reader %d: the row disappeared", reader)
					return
				}
				if _, ok := canonical(got.Value); !ok {
					t.Errorf("reader %d read a torn value: %q", reader, got.Value)
					return
				}
				if got.Revision < 1 {
					t.Errorf("reader %d read revision %d", reader, got.Revision)
					return
				}
			}
		}(r)
	}
	var writersWG sync.WaitGroup
	for w := 0; w < writers; w++ {
		writersWG.Add(1)
		go func(worker int) {
			defer writersWG.Done()
			for i := 0; i < iterations; i++ {
				for {
					current, ok, err := f.s.Get(ctx, key)
					if err != nil || !ok {
						t.Errorf("worker %d get: ok=%v err=%v", worker, ok, err)
						return
					}
					_, err = f.s.Set(ctx, api.Setting{
						Key: key, Value: json.RawMessage(payload(worker, i)), UpdatedBy: fmt.Sprintf("worker-%d", worker),
						CreatedAt: base, UpdatedAt: base.Add(time.Duration(worker*iterations+i) * time.Second),
					}, current.Revision, nil)
					if errors.Is(err, api.ErrRevisionConflict) {
						continue
					}
					if err != nil {
						t.Errorf("worker %d set: %v", worker, err)
						return
					}
					break
				}
			}
		}(w)
	}
	writersWG.Wait()
	close(done)
	readersWG.Wait()

	got, ok, err := f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("final Get: ok=%v err=%v", ok, err)
	}
	final, ok := canonical(got.Value)
	if !ok || final != string(got.Value) {
		t.Fatalf("final value %q is not whole JSON", got.Value)
	}
	if got.Revision != 1+writers*iterations {
		t.Fatalf("final revision = %d, want %d", got.Revision, 1+writers*iterations)
	}
	if !got.CreatedAt.Equal(base) {
		t.Fatalf("created_at = %v: updates moved the row's birth instant", got.CreatedAt)
	}
}

// TestSQLiteStore_TimestampsRoundTripAndNormaliseToUTC writes instants from non
// UTC zones and reads them back. time.Time carries a location, the column is
// TEXT, and scanSetting parses it again: if the write side forgot UTC or the
// format lost precision, Equal would be false here.
func TestSQLiteStore_TimestampsRoundTripAndNormaliseToUTC(t *testing.T) {
	east := time.FixedZone("UTC+8", 8*3600)
	west := time.FixedZone("UTC-5", -5*3600)

	cases := []struct {
		name    string
		created time.Time
		updated time.Time
	}{
		{
			name:    "full nanosecond precision",
			created: time.Date(2026, 3, 1, 8, 15, 30, 987654321, east),
			updated: time.Date(2026, 3, 1, 8, 15, 30, 987654321, east).Add(90 * time.Minute),
		},
		{
			name:    "trailing zero fractions are trimmed by RFC3339Nano",
			created: time.Date(2026, 3, 1, 8, 15, 30, 120000000, east),
			updated: time.Date(2026, 3, 1, 8, 15, 30, 120000000, west),
		},
		{
			name:    "no sub-second part",
			created: time.Date(2026, 3, 1, 8, 15, 30, 0, east),
			updated: time.Date(2026, 3, 2, 23, 59, 59, 0, west),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newSQLFixture(t)
			key := api.KeySMSEmailRegistration
			f.create(t, api.Setting{
				Key: key, Value: json.RawMessage(`true`), UpdatedBy: "ops-1",
				CreatedAt: tc.created, UpdatedAt: tc.updated,
			})
			got, ok, err := f.s.Get(ctx, key)
			if err != nil || !ok {
				t.Fatalf("get: ok=%v err=%v", ok, err)
			}
			if !got.CreatedAt.Equal(tc.created) {
				t.Fatalf("created_at = %v (%v), want the instant %v", got.CreatedAt, got.CreatedAt.Location(), tc.created)
			}
			if !got.UpdatedAt.Equal(tc.updated) {
				t.Fatalf("updated_at = %v (%v), want the instant %v", got.UpdatedAt, got.UpdatedAt.Location(), tc.updated)
			}
			if got.CreatedAt.Location() != time.UTC || got.UpdatedAt.Location() != time.UTC {
				t.Fatalf("timestamps kept a local zone: %v / %v", got.CreatedAt.Location(), got.UpdatedAt.Location())
			}
			raw, ok := f.rawRow(t, key)
			if !ok {
				t.Fatalf("row %q disappeared", key)
			}
			wantCreated := tc.created.UTC().Format(time.RFC3339Nano)
			wantUpdated := tc.updated.UTC().Format(time.RFC3339Nano)
			if raw.createdAt != wantCreated || raw.updatedAt != wantUpdated {
				t.Fatalf("columns = %q / %q, want %q / %q", raw.createdAt, raw.updatedAt, wantCreated, wantUpdated)
			}
			if raw.revision != 1 {
				t.Fatalf("revision column = %d, want 1", raw.revision)
			}
		})
	}
}

// TestPostgresDialect_StatementsAreRebound is the statement-shape guard for the
// new CAS statements: Postgres gets $n placeholders and SQLite keeps `?`.
func TestPostgresDialect_StatementsAreRebound(t *testing.T) {
	for name, statement := range map[string]string{
		"get":        getSQL,
		"insertOnly": insertOnlySQL,
		"updateCAS":  updateCASSQL,
		"seed":       seedSQL,
	} {
		pg := query.Rebind(statement, string(Postgres))
		if strings.Contains(pg, "?") || !strings.Contains(pg, "$1") {
			t.Fatalf("%s: postgres statement not rebound: %s", name, pg)
		}
		lite := query.Rebind(statement, string(SQLite))
		if strings.Contains(lite, "$") || !strings.Contains(lite, "?") {
			t.Fatalf("%s: sqlite statement rebound: %s", name, lite)
		}
	}
}
