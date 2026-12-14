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
}

// rawRow reads one row without going through the adapter, so the assertions on
// created_at / updated_at cannot be satisfied by a decoder that normalises the
// very value under test.
func (f *sqlFixture) rawRow(t *testing.T, key string) (rawRow, bool) {
	t.Helper()
	var row rawRow
	err := f.db.QueryRowContext(context.Background(),
		`SELECT value_json, updated_by, created_at, updated_at FROM system_settings WHERE key = ?`, key).
		Scan(&row.valueJSON, &row.updatedBy, &row.createdAt, &row.updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return rawRow{}, false
	}
	if err != nil {
		t.Fatalf("read raw row %q: %v", key, err)
	}
	return row, true
}

// TestSQLiteStore_GetReturnsTheStoredRowAndAbsenceForAMissingKey covers the read
// path against the engine: the row comes back decoded, a missing key is
// absence (not an error, not a zero value), and the WHERE clause matches the key
// exactly rather than by prefix or by LIKE.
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
		if err := f.s.Set(ctx, setting); err != nil {
			t.Fatalf("seed %q: %v", setting.Key, err)
		}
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
		if got.Key != "" || len(got.Value) != 0 || !got.CreatedAt.IsZero() || !got.UpdatedAt.IsZero() {
			t.Fatalf("Get(%q) returned a zero-is-not-absence value: %+v", absent, got)
		}
	}
}

// TestSQLiteStore_SetInsertsThenUpsertsWithoutMovingCreatedAt drives the
// ON CONFLICT (key) DO UPDATE branch on a real engine: the first Set inserts, the
// second must update in place, keep the row's birth instant and overwrite
// everything else — including the created_at the second write carries, which is
// deliberately different so a copied excluded.created_at would be visible.
func TestSQLiteStore_SetInsertsThenUpsertsWithoutMovingCreatedAt(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	key := "storage.system"

	created := time.Date(2026, 12, 14, 9, 0, 0, 123456789, time.UTC)
	first := api.Setting{
		Key: key, Value: json.RawMessage(`{"bucket":"b1"}`), UpdatedBy: "ops-1",
		CreatedAt: created, UpdatedAt: created,
	}
	if err := f.s.Set(ctx, first); err != nil {
		t.Fatalf("insert: %v", err)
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
	if err := f.s.Set(ctx, second); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if n := f.countKey(t, key); n != 1 {
		t.Fatalf("upsert inserted a second row: %d", n)
	}
	got, ok, err = f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("Get after upsert: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != string(second.Value) {
		t.Fatalf("value after upsert = %s, want %s", got.Value, second.Value)
	}
	if got.UpdatedBy != "ops-2" {
		t.Fatalf("updated_by after upsert = %q, want ops-2", got.UpdatedBy)
	}
	if !got.UpdatedAt.Equal(secondUpdated) {
		t.Fatalf("updated_at after upsert = %v, want %v", got.UpdatedAt, secondUpdated)
	}
	if !got.CreatedAt.Equal(created) {
		t.Fatalf("created_at moved to %v: the upsert must not rewrite the row's birth instant", got.CreatedAt)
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
	if raw.updatedBy != "ops-2" || raw.valueJSON != string(second.Value) {
		t.Fatalf("raw row = %+v", raw)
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
		if err := f.s.Set(ctx, setting); err != nil {
			t.Fatalf("seed %q: %v", setting.Key, err)
		}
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
		if string(row.Value) != string(want.Value) || row.UpdatedBy != want.UpdatedBy {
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

// TestSQLiteStore_ConcurrentSetAndGetKeepOneWholeRow runs writers and readers
// against the real table under -race. Two facts are asserted: the contender set
// collapses into exactly one row, and every value observed at any moment is one
// complete write — never a truncated JSON document.
func TestSQLiteStore_ConcurrentSetAndGetKeepOneWholeRow(t *testing.T) {
	ctx := context.Background()
	f := newSQLFixture(t)
	key := api.KeyAutoRefundEnabled
	base := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)

	// Seed one complete value so a reader never has to treat absence as a
	// concurrency artefact.
	if err := f.s.Set(ctx, api.Setting{
		Key: key, Value: json.RawMessage(`{"worker":-1,"iteration":-1}`), UpdatedBy: "seed",
		CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	payload := func(worker, iteration int) string {
		return fmt.Sprintf(`{"worker":%d,"iteration":%d}`, worker, iteration)
	}
	// canonical decodes a value taken from the table and rebuilds the payload it
	// must have been. Decoding proves it is not torn in the middle.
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

	const (
		writers        = 8
		iterations     = 6
		readers        = 4
		readsPerReader = 25
	)

	var wg sync.WaitGroup
	wg.Add(writers + readers)
	for w := 0; w < writers; w++ {
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				stamp := base.Add(time.Duration(worker*iterations+i) * time.Second)
				value := json.RawMessage(payload(worker, i))
				if err := f.s.Set(ctx, api.Setting{
					Key: key, Value: value, UpdatedBy: fmt.Sprintf("worker-%d", worker),
					CreatedAt: stamp, UpdatedAt: stamp,
				}); err != nil {
					t.Errorf("worker %d set: %v", worker, err)
					return
				}
				got, ok, err := f.s.Get(ctx, key)
				if err != nil {
					t.Errorf("worker %d get: %v", worker, err)
					return
				}
				if !ok {
					t.Errorf("worker %d: the only row disappeared mid-write", worker)
					return
				}
				if _, ok := canonical(got.Value); !ok {
					t.Errorf("worker %d read a torn value: %q", worker, got.Value)
					return
				}
			}
		}(w)
	}
	for r := 0; r < readers; r++ {
		go func(reader int) {
			defer wg.Done()
			for i := 0; i < readsPerReader; i++ {
				got, ok, err := f.s.Get(ctx, key)
				if err != nil {
					t.Errorf("reader %d get: %v", reader, err)
					return
				}
				if !ok {
					t.Errorf("reader %d: the only row disappeared mid-write", reader)
					return
				}
				if _, ok := canonical(got.Value); !ok {
					t.Errorf("reader %d read a torn value: %q", reader, got.Value)
					return
				}
			}
		}(r)
	}
	wg.Wait()

	if n := f.countKey(t, key); n != 1 {
		t.Fatalf("rows for %q = %d, want exactly 1", key, n)
	}
	got, ok, err := f.s.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("final Get: ok=%v err=%v", ok, err)
	}
	final, ok := canonical(got.Value)
	if !ok {
		t.Fatalf("final value is not whole JSON: %q", got.Value)
	}
	if final != string(got.Value) {
		t.Fatalf("final value %q is not the canonical payload %q", got.Value, final)
	}
	if !strings.HasPrefix(got.UpdatedBy, "worker-") {
		t.Fatalf("final updated_by = %q, want one of the writer actors", got.UpdatedBy)
	}
	if !got.CreatedAt.Equal(base) {
		t.Fatalf("created_at = %v: concurrent writers moved the row's birth instant", got.CreatedAt)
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
			if err := f.s.Set(ctx, api.Setting{
				Key: key, Value: json.RawMessage(`true`), UpdatedBy: "ops-1",
				CreatedAt: tc.created, UpdatedAt: tc.updated,
			}); err != nil {
				t.Fatalf("set: %v", err)
			}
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
		})
	}
}
