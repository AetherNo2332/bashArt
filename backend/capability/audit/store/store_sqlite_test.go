package store

// Real-database tests: every case below runs the production migrations and the
// production SQL against an in-memory SQLite database. There is no fake port in
// this file on purpose — the fake in store_test.go proves the statement shapes,
// while these cases prove the statements are actually valid and produce the
// documented rows, counts and ordering.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

// openLedger returns a store wired exactly as assembly/ wires it, over a real
// in-memory SQLite database with every production migration applied.
//
// MaxOpenConns(1) is what modernc's ":memory:" needs (the schema lives on one
// connection), and it doubles as a leak detector: Page must close the count
// cursor before it opens the page cursor, otherwise the second query blocks
// forever instead of quietly borrowing a second connection.
func openLedger(t *testing.T) (*S, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	s, err := New(Deps{DB: wrapped})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, db
}

func mustInsert(t *testing.T, s *S, entries ...api.Entry) {
	t.Helper()
	for _, entry := range entries {
		if err := s.Insert(context.Background(), entry); err != nil {
			t.Fatalf("insert %q: %v", entry.ID, err)
		}
	}
}

func mustPage(t *testing.T, s *S, filter api.Filter) ([]api.Entry, int64) {
	t.Helper()
	entries, total, err := s.Page(context.Background(), filter)
	if err != nil {
		t.Fatalf("page %+v: %v", filter, err)
	}
	return entries, total
}

func assertIDs(t *testing.T, entries []api.Entry, want ...string) {
	t.Helper()
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.ID)
	}
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}

var ledgerBase = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

func ledgerEntry(id, actor, action, targetType, targetID string, at time.Time) api.Entry {
	return api.Entry{
		ID:          id,
		ActorUserID: actor,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     "summary of " + id,
		Metadata:    map[string]string{"seed": id},
		CreatedAt:   at,
	}
}

// seedLedger writes five rows that overlap on every filterable column: "u1"
// appears under two target types and two actors, and "admin" appears under two
// actions. A WHERE placeholder bound to the wrong column or bound with the
// wrong argument returns a different set instead of quietly matching something.
func seedLedger(t *testing.T, s *S) {
	t.Helper()
	mustInsert(t, s,
		ledgerEntry("e1", "admin", "user.suspend", "user", "u1", ledgerBase.Add(1*time.Second)),
		ledgerEntry("e2", "admin", "user.suspend", "user", "u2", ledgerBase.Add(2*time.Second)),
		ledgerEntry("e3", "admin", "asset.delete", "asset", "u1", ledgerBase.Add(3*time.Second)),
		ledgerEntry("e4", "ops", "user.suspend", "user", "u1", ledgerBase.Add(4*time.Second)),
		ledgerEntry("e5", "ops", "asset.delete", "asset", "u9", ledgerBase.Add(5*time.Second)),
	)
}

// TestInsert_Page_RoundTripsEveryColumnOnARealDatabase covers the eight columns
// end to end: what Insert writes is exactly what Page reads back, metadata
// included.
func TestInsert_Page_RoundTripsEveryColumnOnARealDatabase(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)

	at := time.Date(2026, 12, 14, 9, 30, 45, 123456789, time.UTC)
	want := api.Entry{
		ID:          "evt-1",
		ActorUserID: "admin-7",
		Action:      "user.suspend",
		TargetType:  "user",
		TargetID:    "u-42",
		Summary:     "suspended for abuse",
		Reason:      "repeated abuse reports",
		RequestID:   "req-1",
		TraceID:     "trace-1",
		Metadata:    map[string]string{"a": "1"},
		CreatedAt:   at,
	}
	if err := s.Insert(ctx, want); err != nil {
		t.Fatalf("insert: %v", err)
	}

	// The bytes in the row: no column is dropped, renamed, defaulted or mangled.
	var (
		id, actor, action, targetType, targetID, summary, metadata, created string
		reason, requestID, traceID                                          string
	)
	if err := db.QueryRowContext(ctx, `SELECT id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id
		FROM admin_audit_events WHERE id = ?`, want.ID).
		Scan(&id, &actor, &action, &targetType, &targetID, &summary, &metadata, &created, &reason, &requestID, &traceID); err != nil {
		t.Fatalf("read raw row: %v", err)
	}
	if id != want.ID || actor != want.ActorUserID || action != want.Action || targetType != want.TargetType ||
		targetID != want.TargetID || summary != want.Summary {
		t.Fatalf("columns = %q %q %q %q %q %q", id, actor, action, targetType, targetID, summary)
	}
	if metadata != `{"a":"1"}` {
		t.Fatalf("metadata_json = %q", metadata)
	}
	if created != at.Format(time.RFC3339Nano) {
		t.Fatalf("created_at = %q, want %q", created, at.Format(time.RFC3339Nano))
	}
	if reason != want.Reason || requestID != want.RequestID || traceID != want.TraceID {
		t.Fatalf("correlation columns = %q %q %q", reason, requestID, traceID)
	}

	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("total = %d, entries = %d", total, len(entries))
	}
	got := entries[0]
	if got.ID != want.ID || got.ActorUserID != want.ActorUserID || got.Action != want.Action ||
		got.TargetType != want.TargetType || got.TargetID != want.TargetID || got.Summary != want.Summary ||
		got.Reason != want.Reason || got.RequestID != want.RequestID || got.TraceID != want.TraceID {
		t.Fatalf("entry = %+v", got)
	}
	if got.Metadata["a"] != "1" || len(got.Metadata) != 1 {
		t.Fatalf("metadata = %#v", got.Metadata)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("created_at = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	if got.CreatedAt.Format(time.RFC3339Nano) != at.Format(time.RFC3339Nano) {
		t.Fatalf("created_at text = %v, want %v", got.CreatedAt.Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
	}
	if got.CreatedAt.Location() != time.UTC {
		t.Fatalf("created_at location = %v, want UTC", got.CreatedAt.Location())
	}

	// A nil metadata map is stored as "{}" and read back as no metadata at all.
	if err := s.Insert(ctx, api.Entry{ID: "evt-2", ActorUserID: "admin-7", Action: "user.restore",
		TargetType: "user", TargetID: "u-42", CreatedAt: at.Add(time.Second)}); err != nil {
		t.Fatalf("insert without metadata: %v", err)
	}
	entries, total = mustPage(t, s, api.Filter{Limit: 10})
	if total != 2 || len(entries) != 2 {
		t.Fatalf("total = %d, entries = %d", total, len(entries))
	}
	if entries[0].ID != "evt-2" || entries[0].Metadata != nil {
		t.Fatalf("metadata-less row = %+v", entries[0])
	}
}

// TestInsert_StoresCreatedAtAsUTCRFC3339Nano pins the write-side timestamp
// format: whatever zone the caller passes is normalised to UTC.
func TestInsert_StoresCreatedAtAsUTCRFC3339Nano(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)

	zone := time.FixedZone("UTC+8", 8*60*60)
	local := time.Date(2026, 12, 14, 17, 30, 45, 987654321, zone)
	mustInsert(t, s, api.Entry{ID: "z1", ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: local})

	var created string
	if err := db.QueryRowContext(ctx, `SELECT created_at FROM admin_audit_events WHERE id = 'z1'`).Scan(&created); err != nil {
		t.Fatalf("read created_at: %v", err)
	}
	if created != local.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("created_at = %q, want %q", created, local.UTC().Format(time.RFC3339Nano))
	}
	if strings.Contains(created, "+08:00") || !strings.HasSuffix(created, "Z") {
		t.Fatalf("created_at is not UTC: %q", created)
	}

	entries, _ := mustPage(t, s, api.Filter{Limit: 10})
	if !entries[0].CreatedAt.Equal(local) || entries[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("read back %v (%v)", entries[0].CreatedAt, entries[0].CreatedAt.Location())
	}
}

// TestPage_ReturnsUTCForAnOffsetWrittenByAnotherWriter is the read-side half of
// the timestamp rule: a column value that carries its own offset must still come
// back as the same instant in UTC, so a page never depends on the server zone.
func TestPage_ReturnsUTCForAnOffsetWrittenByAnotherWriter(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)
	mustInsert(t, s, api.Entry{ID: "z2", ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: ledgerBase})

	if _, err := db.ExecContext(ctx, `UPDATE admin_audit_events SET created_at = '2026-12-14T17:30:45.987654321+08:00' WHERE id = 'z2'`); err != nil {
		t.Fatalf("rewrite created_at: %v", err)
	}
	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("total = %d, entries = %d", total, len(entries))
	}
	got := entries[0].CreatedAt
	if got.Location() != time.UTC {
		t.Fatalf("location = %v, want UTC", got.Location())
	}
	if want := time.Date(2026, 12, 14, 9, 30, 45, 987654321, time.UTC); !got.Equal(want) {
		t.Fatalf("created_at = %v, want %v", got, want)
	}
}

// TestPage_RejectsCorruptMetadataJSONInsteadOfReturningAZeroValue feeds the read
// path the metadata values a corrupted (or foreign-written) row can hold. Every
// one of them is an error: an audit query never silently reports "no metadata".
func TestPage_RejectsCorruptMetadataJSONInsteadOfReturningAZeroValue(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)
	mustInsert(t, s, api.Entry{ID: "m1", ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: ledgerBase})

	for _, corrupt := range []string{`{bad`, `{"a":1}`, `[]`, `null`, `"text"`, ``, `   `, `{"a":"1"} trailing`} {
		if _, err := db.ExecContext(ctx, `UPDATE admin_audit_events SET metadata_json = ? WHERE id = 'm1'`, corrupt); err != nil {
			t.Fatalf("seed %q: %v", corrupt, err)
		}
		entries, total, err := s.Page(ctx, api.Filter{Limit: 10})
		if err == nil {
			t.Fatalf("metadata %q read back as %#v (total %d); want an error", corrupt, entries, total)
		}
		if !strings.Contains(err.Error(), "metadata_json") {
			t.Fatalf("metadata %q error = %v, want a metadata_json diagnosis", corrupt, err)
		}
	}

	// The healthy object still round-trips after all that corruption.
	if _, err := db.ExecContext(ctx, `UPDATE admin_audit_events SET metadata_json = '{"a":"1"}' WHERE id = 'm1'`); err != nil {
		t.Fatalf("restore metadata: %v", err)
	}
	entries, _ := mustPage(t, s, api.Filter{Limit: 10})
	if entries[0].Metadata["a"] != "1" {
		t.Fatalf("metadata = %#v", entries[0].Metadata)
	}
}

// TestPage_FiltersOnEveryColumnAgainstTheDatabase exercises the WHERE clause on
// a real database: single column, every combination, and values that would be
// injection if the port concatenated instead of binding.
func TestPage_FiltersOnEveryColumnAgainstTheDatabase(t *testing.T) {
	s, _ := openLedger(t)
	seedLedger(t, s)

	window := func(f api.Filter) api.Filter { f.Limit = 10; return f }
	cases := []struct {
		name   string
		filter api.Filter
		want   []string
	}{
		{"no condition reads the whole table", window(api.Filter{}), []string{"e5", "e4", "e3", "e2", "e1"}},
		{"actor", window(api.Filter{ActorUserID: "admin"}), []string{"e3", "e2", "e1"}},
		{"action", window(api.Filter{Action: "user.suspend"}), []string{"e4", "e2", "e1"}},
		{"target type", window(api.Filter{TargetType: "asset"}), []string{"e5", "e3"}},
		{"target id", window(api.Filter{TargetID: "u1"}), []string{"e4", "e3", "e1"}},
		{"actor and target type", window(api.Filter{ActorUserID: "admin", TargetType: "user"}), []string{"e2", "e1"}},
		{"action and target id", window(api.Filter{Action: "asset.delete", TargetID: "u1"}), []string{"e3"}},
		{"actor and action", window(api.Filter{ActorUserID: "ops", Action: "user.suspend"}), []string{"e4"}},
		// These two pin the argument order: swapping any two bound values turns
		// a one-row hit into a zero-row miss.
		{"all four", window(api.Filter{ActorUserID: "admin", Action: "user.suspend", TargetType: "user", TargetID: "u1"}), []string{"e1"}},
		{"all four again", window(api.Filter{ActorUserID: "ops", Action: "asset.delete", TargetType: "asset", TargetID: "u9"}), []string{"e5"}},
		{"value only in another column", window(api.Filter{Action: "admin"}), nil},
		{"no match", window(api.Filter{ActorUserID: "nobody"}), nil},
		// Bound values, not concatenated SQL: these must match nothing and must
		// not damage the table.
		{"quoted injection", window(api.Filter{ActorUserID: "admin' OR 1=1 --"}), nil},
		{"statement tail", window(api.Filter{TargetID: "u1; DROP TABLE admin_audit_events"}), nil},
		{"wildcard", window(api.Filter{Action: "%"}), nil},
	}
	for _, tc := range cases {
		entries, total := mustPage(t, s, tc.filter)
		assertIDs(t, entries, tc.want...)
		if total != int64(len(tc.want)) {
			t.Fatalf("%s: total = %d, want %d", tc.name, total, len(tc.want))
		}
	}

	// The table is intact after every hostile value.
	if _, total := mustPage(t, s, api.Filter{Limit: 10}); total != 5 {
		t.Fatalf("rows after hostile filters = %d, want 5", total)
	}
}

// TestPage_TotalIsTheFilteredCountNotThePageLength covers the two-query split:
// total counts every match, the page only carries LIMIT rows.
func TestPage_TotalIsTheFilteredCountNotThePageLength(t *testing.T) {
	s, _ := openLedger(t)
	seedLedger(t, s)

	entries, total := mustPage(t, s, api.Filter{ActorUserID: "admin", Limit: 1})
	assertIDs(t, entries, "e3")
	if total != 3 {
		t.Fatalf("filtered total = %d, want 3", total)
	}

	entries, total = mustPage(t, s, api.Filter{ActorUserID: "admin", Limit: 1, Offset: 2})
	assertIDs(t, entries, "e1")
	if total != 3 {
		t.Fatalf("filtered total after offset = %d, want 3", total)
	}

	entries, total = mustPage(t, s, api.Filter{Limit: 2})
	assertIDs(t, entries, "e5", "e4")
	if total != 5 {
		t.Fatalf("unfiltered total = %d, want 5", total)
	}

	entries, total = mustPage(t, s, api.Filter{Limit: 10, Offset: 99})
	assertIDs(t, entries)
	if total != 5 {
		t.Fatalf("total past the end = %d, want 5", total)
	}
}

// TestPage_WalksTheWholeTableByLimitAndOffset proves the window truncates
// without gaps or repeats on a real database.
func TestPage_WalksTheWholeTableByLimitAndOffset(t *testing.T) {
	s, _ := openLedger(t)
	seedLedger(t, s)

	var walked []string
	for offset := 0; offset <= 8; offset += 2 {
		entries, total := mustPage(t, s, api.Filter{Limit: 2, Offset: offset})
		if total != 5 {
			t.Fatalf("offset %d: total = %d, want 5", offset, total)
		}
		limit := 2
		if remaining := 5 - offset; remaining < limit {
			limit = remaining
		}
		if limit < 0 {
			limit = 0
		}
		if len(entries) != limit {
			t.Fatalf("offset %d: entries = %d, want %d", offset, len(entries), limit)
		}
		for _, entry := range entries {
			walked = append(walked, entry.ID)
		}
	}
	assertIDs(t, toEntries(walked), "e5", "e4", "e3", "e2", "e1")
}

func toEntries(ids []string) []api.Entry {
	out := make([]api.Entry, 0, len(ids))
	for _, id := range ids {
		out = append(out, api.Entry{ID: id})
	}
	return out
}

// TestPage_OrderIsCreatedAtThenIDDescending pins the tie-break: three rows share
// a timestamp, and insertion order is deliberately not id order, so a statement
// that forgot ", id DESC" would come back in rowid order.
func TestPage_OrderIsCreatedAtThenIDDescending(t *testing.T) {
	s, _ := openLedger(t)
	for _, id := range []string{"mmm", "zzz", "aaa"} {
		mustInsert(t, s, api.Entry{ID: id, ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: ledgerBase})
	}
	mustInsert(t, s, api.Entry{ID: "later", ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: ledgerBase.Add(time.Second)})

	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	assertIDs(t, entries, "later", "zzz", "mmm", "aaa")
	if total != 4 {
		t.Fatalf("total = %d, want 4", total)
	}

	// The tie-break survives pagination: page boundaries never reorder the ties.
	first, _ := mustPage(t, s, api.Filter{Limit: 2})
	second, _ := mustPage(t, s, api.Filter{Limit: 2, Offset: 2})
	assertIDs(t, first, "later", "zzz")
	assertIDs(t, second, "mmm", "aaa")
}

// TestPage_NormalisesTheWindowSoNoNegativeLimitReachesTheDriver covers the
// window contract on a real database: SQLite reads LIMIT -1 as "no limit" and
// LIMIT 0 as "no rows", so an un-normalised window would make SQLite and
// PostgreSQL (which rejects a negative LIMIT) answer the same filter differently.
func TestPage_NormalisesTheWindowSoNoNegativeLimitReachesTheDriver(t *testing.T) {
	s, _ := openLedger(t)
	const rows = 120
	entries := make([]api.Entry, 0, rows)
	for i := 0; i < rows; i++ {
		entries = append(entries, api.Entry{
			ID:          fmt.Sprintf("w%03d", i),
			ActorUserID: "admin",
			Action:      "x",
			TargetType:  "user",
			CreatedAt:   ledgerBase.Add(time.Duration(i) * time.Second),
		})
	}
	mustInsert(t, s, entries...)

	cases := []struct {
		name       string
		filter     api.Filter
		wantRows   int
		wantTotal  int64
		wantNewest string
	}{
		{"unset limit means the default page", api.Filter{}, api.DefaultPageLimit, rows, "w119"},
		{"negative limit means the default page", api.Filter{Limit: -1}, api.DefaultPageLimit, rows, "w119"},
		{"over the cap is clamped", api.Filter{Limit: 1000}, api.MaxPageLimit, rows, "w119"},
		{"negative offset is zero", api.Filter{Limit: 3, Offset: -5}, 3, rows, "w119"},
		{"inside the window is untouched", api.Filter{Limit: 100, Offset: 119}, 1, rows, "w000"},
	}
	for _, tc := range cases {
		entries, total := mustPage(t, s, tc.filter)
		if len(entries) != tc.wantRows {
			t.Fatalf("%s: entries = %d, want %d", tc.name, len(entries), tc.wantRows)
		}
		if total != tc.wantTotal {
			t.Fatalf("%s: total = %d, want %d", tc.name, total, tc.wantTotal)
		}
		if entries[0].ID != tc.wantNewest {
			t.Fatalf("%s: newest = %q, want %q", tc.name, entries[0].ID, tc.wantNewest)
		}
	}
}

// TestInsert_SecondInsertWithTheSameIDFailsAndKeepsTheFirstRow proves the
// append-only ledger is a physical constraint, not a coding convention: the
// primary key refuses the second write and the recorded row is untouched.
func TestInsert_SecondInsertWithTheSameIDFailsAndKeepsTheFirstRow(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)

	first := api.Entry{
		ID: "dup", ActorUserID: "admin", Action: "user.suspend", TargetType: "user",
		TargetID: "u1", Summary: "original", Metadata: map[string]string{"v": "1"}, CreatedAt: ledgerBase,
	}
	mustInsert(t, s, first)

	var schema string
	if err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'admin_audit_events'`).Scan(&schema); err != nil {
		t.Fatalf("read schema: %v", err)
	}
	if !strings.Contains(strings.ToUpper(schema), "PRIMARY KEY") {
		t.Fatalf("admin_audit_events has no primary key: %s", schema)
	}

	overwrite := api.Entry{
		ID: "dup", ActorUserID: "attacker", Action: "user.restore", TargetType: "asset",
		TargetID: "u9", Summary: "rewritten", Metadata: map[string]string{"v": "2"}, CreatedAt: ledgerBase.Add(time.Hour),
	}
	err := s.Insert(ctx, overwrite)
	if err == nil {
		t.Fatal("second insert with the same id was accepted: the ledger is rewritable")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("error = %v, want a unique-constraint rejection", err)
	}

	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("rows after rejected insert = %d (total %d), want 1", len(entries), total)
	}
	got := entries[0]
	if got.ActorUserID != first.ActorUserID || got.Action != first.Action || got.TargetType != first.TargetType ||
		got.TargetID != first.TargetID || got.Summary != first.Summary || got.Metadata["v"] != "1" ||
		!got.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("recorded row was rewritten: %+v", got)
	}

	// The rejected statement did not poison the connection either.
	mustInsert(t, s, api.Entry{ID: "dup-2", ActorUserID: "admin", Action: "x", TargetType: "user", CreatedAt: ledgerBase.Add(2 * time.Second)})
	if _, total := mustPage(t, s, api.Filter{Limit: 10}); total != 2 {
		t.Fatalf("rows after follow-up insert = %d, want 2", total)
	}
}

// TestInsert_SixteenConcurrentAppendsAllLand is the append-only write path under
// -race: every goroutine must succeed and every row must be readable.
func TestInsert_SixteenConcurrentAppendsAllLand(t *testing.T) {
	s, _ := openLedger(t)
	const writers = 16

	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		errs  = make([]error, writers)
	)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = s.Insert(context.Background(), api.Entry{
				ID:          fmt.Sprintf("c%02d", i),
				ActorUserID: "admin",
				Action:      "user.suspend",
				TargetType:  "user",
				TargetID:    fmt.Sprintf("u%02d", i),
				Summary:     "concurrent append",
				Metadata:    map[string]string{"i": fmt.Sprintf("%d", i)},
				CreatedAt:   ledgerBase.Add(time.Duration(i) * time.Millisecond),
			})
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	entries, total := mustPage(t, s, api.Filter{Limit: api.MaxPageLimit})
	if total != writers || len(entries) != writers {
		t.Fatalf("total = %d, entries = %d, want %d", total, len(entries), writers)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if seen[entry.ID] {
			t.Fatalf("duplicate id %q in one page", entry.ID)
		}
		seen[entry.ID] = true
	}
	if len(seen) != writers {
		t.Fatalf("distinct ids = %d, want %d", len(seen), writers)
	}
}

// TestPage_ConcurrentReadsAndAppendsAreRaceFree runs Page and Insert at the same
// time: -race proves no shared mutable state, and each page must stay a
// consistent snapshot of one page's rows with a plausible total.
func TestPage_ConcurrentReadsAndAppendsAreRaceFree(t *testing.T) {
	s, _ := openLedger(t)
	const (
		writers   = 8
		perWriter = 2
		readers   = 4
		readsEach = 8
		wantTotal = writers * perWriter
	)

	var (
		wg        sync.WaitGroup
		start     = make(chan struct{})
		writeErrs = make([]error, writers*perWriter)
		readErrs  = make([]error, readers*readsEach)
	)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			<-start
			for j := 0; j < perWriter; j++ {
				writeErrs[w*perWriter+j] = s.Insert(context.Background(), api.Entry{
					ID:          fmt.Sprintf("w%d-%d", w, j),
					ActorUserID: "admin",
					Action:      "user.suspend",
					TargetType:  "user",
					CreatedAt:   ledgerBase.Add(time.Duration(w*perWriter+j) * time.Millisecond),
				})
			}
		}(w)
	}
	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			<-start
			for k := 0; k < readsEach; k++ {
				entries, total, err := s.Page(context.Background(), api.Filter{Limit: api.MaxPageLimit})
				if err != nil {
					readErrs[r*readsEach+k] = err
					continue
				}
				if total < 0 || total > wantTotal {
					readErrs[r*readsEach+k] = fmt.Errorf("total %d outside [0,%d]", total, wantTotal)
					continue
				}
				if len(entries) > wantTotal {
					readErrs[r*readsEach+k] = fmt.Errorf("%d rows on one page, only %d were written", len(entries), wantTotal)
					continue
				}
				// The count is read before the page, so on an append-only ledger
				// the page can only see at least as many rows as that count —
				// never fewer, and never a torn row.
				if int64(len(entries)) < total {
					readErrs[r*readsEach+k] = fmt.Errorf("%d rows on a page whose earlier count was %d", len(entries), total)
				}
			}
		}(r)
	}
	close(start)
	wg.Wait()

	for i, err := range writeErrs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	for i, err := range readErrs {
		if err != nil {
			t.Fatalf("reader %d: %v", i, err)
		}
	}
	entries, total := mustPage(t, s, api.Filter{Limit: api.MaxPageLimit})
	if total != wantTotal || len(entries) != wantTotal {
		t.Fatalf("total = %d, entries = %d, want %d", total, len(entries), wantTotal)
	}
}

// TestAuditEntry_RequestTraceReasonRoundTrip pins the three accountability
// columns on a real migrated database: the audit row is written with a reason
// and correlation ids, and the page returns exactly those values.
func TestAuditEntry_RequestTraceReasonRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, _ := openLedger(t)
	want := api.Entry{
		ID:          "evt-corr",
		ActorUserID: "admin-9",
		Action:      "billing.admin_grant",
		TargetType:  "billing_user",
		TargetID:    "u-7",
		Summary:     "admin grant 100 microcredits to u-7",
		Reason:      "manual correction",
		RequestID:   "req-abc",
		TraceID:     "trace-abc",
		Metadata:    map[string]string{"amount_microcredits": "100"},
		CreatedAt:   ledgerBase,
	}
	if err := s.Insert(ctx, want); err != nil {
		t.Fatalf("insert: %v", err)
	}
	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("total = %d entries = %d", total, len(entries))
	}
	got := entries[0]
	if got.Reason != want.Reason || got.RequestID != want.RequestID || got.TraceID != want.TraceID {
		t.Fatalf("round trip lost correlation fields: %+v", got)
	}
	if got.Summary != want.Summary || got.Metadata["amount_microcredits"] != "100" {
		t.Fatalf("round trip lost the rest of the entry: %+v", got)
	}
}

// TestAuditStore_InsertTxCommitsAndRollsBackWithCaller proves the audit write
// follows the caller's transaction: committed when the caller commits and gone
// when the caller rolls back. This is the atomicity the business hooks rely on.
func TestAuditStore_InsertTxCommitsAndRollsBackWithCaller(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}

	committed := ledgerEntry("tx-committed", "admin", "user.suspend", "user", "u1", ledgerBase)
	if err := wrapped.Atomic(ctx, func(txn tx.Tx) error {
		return s.InsertTx(ctx, txn, committed)
	}); err != nil {
		t.Fatalf("insert tx: %v", err)
	}

	boom := errors.New("forced rollback")
	rolledBack := ledgerEntry("tx-rolled-back", "admin", "user.suspend", "user", "u2", ledgerBase.Add(time.Second))
	if err := wrapped.Atomic(ctx, func(txn tx.Tx) error {
		if err := s.InsertTx(ctx, txn, rolledBack); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("Atomic error = %v, want forced rollback", err)
	}

	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("after commit+rollback total=%d entries=%d, want only the committed row", total, len(entries))
	}
	assertIDs(t, entries, "tx-committed")
}

// TestAuditEntry_SnapshotColumnsRoundTrip pins the append-time snapshot columns
// (ruling L5): what Insert writes is exactly what Page reads back, and the raw
// row carries the three columns with empty-string defaults when unset.
func TestAuditEntry_SnapshotColumnsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, db := openLedger(t)
	want := api.Entry{
		ID:                  "evt-snapshot",
		ActorUserID:         "admin-9",
		Action:              "identity.user_login",
		TargetType:          api.TargetTypeIdentityUser,
		TargetID:            "u-7",
		Summary:             "admin-9 signed in",
		SnapshotUsername:    "alice",
		SnapshotDisplayName: "Alice Walker",
		SnapshotAccount:     "alice@example.com",
		Metadata:            map[string]string{api.MetadataMethod: "POST"},
		CreatedAt:           ledgerBase,
	}
	if err := s.Insert(ctx, want); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var (
		username, displayName, account string
	)
	if err := db.QueryRowContext(ctx, `SELECT snapshot_username, snapshot_display_name, snapshot_account
		FROM admin_audit_events WHERE id = ?`, want.ID).
		Scan(&username, &displayName, &account); err != nil {
		t.Fatalf("read raw snapshot row: %v", err)
	}
	if username != want.SnapshotUsername || displayName != want.SnapshotDisplayName || account != want.SnapshotAccount {
		t.Fatalf("raw snapshot columns = %q %q %q", username, displayName, account)
	}

	entries, total := mustPage(t, s, api.Filter{Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("total = %d, entries = %d", total, len(entries))
	}
	got := entries[0]
	if got.SnapshotUsername != want.SnapshotUsername || got.SnapshotDisplayName != want.SnapshotDisplayName ||
		got.SnapshotAccount != want.SnapshotAccount {
		t.Fatalf("snapshot round trip lost fields: %+v", got)
	}

	// A row without snapshots keeps empty-string columns, not NULL.
	mustInsert(t, s, api.Entry{ID: "evt-no-snapshot", ActorUserID: "admin", Action: "x",
		TargetType: "user", CreatedAt: ledgerBase.Add(time.Second)})
	var emptyUser, emptyName, emptyAccount string
	if err := db.QueryRowContext(ctx, `SELECT snapshot_username, snapshot_display_name, snapshot_account
		FROM admin_audit_events WHERE id = 'evt-no-snapshot'`).
		Scan(&emptyUser, &emptyName, &emptyAccount); err != nil {
		t.Fatalf("read defaults: %v", err)
	}
	if emptyUser != "" || emptyName != "" || emptyAccount != "" {
		t.Fatalf("snapshot defaults = %q %q %q, want empty strings", emptyUser, emptyName, emptyAccount)
	}
}

// TestPage_FiltersByMethodAndKeyword exercises the two new read arms against a
// real database: method matches the metadata value exactly; keyword is a
// substring match over the snapshot columns and the summary.
func TestPage_FiltersByMethodAndKeyword(t *testing.T) {
	s, _ := openLedger(t)
	mustInsert(t, s,
		api.Entry{ID: "k1", ActorUserID: "admin", Action: "identity.user_login", TargetType: "user",
			Summary: "alice signed in", SnapshotUsername: "alice", SnapshotDisplayName: "Alice Walker",
			SnapshotAccount: "alice@example.com", Metadata: map[string]string{api.MetadataMethod: "POST"}, CreatedAt: ledgerBase},
		api.Entry{ID: "k2", ActorUserID: "admin", Action: "identity.user_logout", TargetType: "user",
			Summary: "bob signed out", SnapshotUsername: "bob", SnapshotDisplayName: "Bob Brown",
			SnapshotAccount: "bob@example.com", Metadata: map[string]string{api.MetadataMethod: "GET"}, CreatedAt: ledgerBase.Add(time.Second)},
		api.Entry{ID: "k3", ActorUserID: "admin", Action: "identity.user_login", TargetType: "user",
			Summary: "carol signed in", SnapshotUsername: "carol", SnapshotDisplayName: "Carol Clark",
			SnapshotAccount: "carol@example.com", Metadata: map[string]string{api.MetadataMethod: "POST"}, CreatedAt: ledgerBase.Add(2 * time.Second)},
	)

	cases := []struct {
		name   string
		filter api.Filter
		want   []string
	}{
		{"method exact match", api.Filter{Method: "POST", Limit: 10}, []string{"k3", "k1"}},
		{"method no match", api.Filter{Method: "DELETE", Limit: 10}, nil},
		{"keyword matches snapshot username", api.Filter{Keyword: "alice", Limit: 10}, []string{"k1"}},
		{"keyword matches snapshot display name", api.Filter{Keyword: "Walker", Limit: 10}, []string{"k1"}},
		{"keyword matches snapshot account", api.Filter{Keyword: "bob@example", Limit: 10}, []string{"k2"}},
		{"keyword matches summary", api.Filter{Keyword: "signed out", Limit: 10}, []string{"k2"}},
		{"keyword no match", api.Filter{Keyword: "zzz", Limit: 10}, nil},
		{"method and keyword combined", api.Filter{Method: "POST", Keyword: "carol", Limit: 10}, []string{"k3"}},
	}
	for _, tc := range cases {
		entries, total := mustPage(t, s, tc.filter)
		assertIDs(t, entries, tc.want...)
		if total != int64(len(tc.want)) {
			t.Fatalf("%s: total = %d, want %d", tc.name, total, len(tc.want))
		}
	}
}

// TestPage_MethodFilterMatchesStoredMetadataValue pins the method arm to the
// metadata value: a method filter never matches the HTTP method of this read
// request itself, and a wildcard in the filter matches literally.
func TestPage_MethodFilterMatchesStoredMetadataValue(t *testing.T) {
	s, _ := openLedger(t)
	mustInsert(t, s, api.Entry{ID: "m1", ActorUserID: "admin", Action: "x", TargetType: "user",
		Metadata: map[string]string{api.MetadataMethod: "POST"}, CreatedAt: ledgerBase})

	entries, total := mustPage(t, s, api.Filter{Method: "POS%", Limit: 10})
	if total != 0 || len(entries) != 0 {
		t.Fatalf("wildcard method should match nothing: total=%d entries=%d", total, len(entries))
	}
}
