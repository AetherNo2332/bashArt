package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	_ "modernc.org/sqlite"
)

func TestOpenDefaultsAndValidates(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	got, err := Open(raw, "")
	if err != nil {
		t.Fatalf("open empty dialect: %v", err)
	}
	if got.Dialect() != sqltext.Postgres {
		t.Fatalf("empty dialect = %q, want postgres", got.Dialect())
	}

	got, err = Open(raw, "sqlite")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if got.Dialect() != sqltext.SQLite {
		t.Fatalf("dialect = %q, want sqlite", got.Dialect())
	}

	if _, err := Open(raw, "mariadb"); err == nil {
		t.Fatal("expected unknown dialect error")
	}
	if _, err := Open(nil, "sqlite"); err == nil {
		t.Fatal("expected nil connection error")
	}
}

func TestDialectOf(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	db, err := Open(raw, "sqlite")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	if got := DialectOf(db); got != SQLite {
		t.Fatalf("DialectOf(*DB) = %q, want sqlite", got)
	}

	var txDialect Dialect
	if err := db.Atomic(ctx, func(txn tx.Tx) error {
		txDialect = DialectOf(txn)
		return nil
	}); err != nil {
		t.Fatalf("atomic: %v", err)
	}
	if txDialect != SQLite {
		t.Fatalf("DialectOf(*Tx) = %q, want sqlite", txDialect)
	}

	if got := DialectOf(struct{}{}); got != Postgres {
		t.Fatalf("DialectOf(unknown) = %q, want postgres", got)
	}
	if got := DialectOf(nil); got != Postgres {
		t.Fatalf("DialectOf(nil) = %q, want postgres", got)
	}
}

func TestSQLiteExecQueryAtomic(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	raw.SetMaxOpenConns(1)

	db, err := Open(raw, "sqlite")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	_, err = db.Exec(ctx, `CREATE TABLE smoke (
		id TEXT PRIMARY KEY,
		n INTEGER,
		active INTEGER,
		created TEXT
	)`)
	if err != nil {
		t.Fatalf("create table: %v", err)
	}

	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if _, err := db.Exec(ctx,
		`INSERT INTO smoke (id, n, active, created) VALUES (?, ?, ?, ?)`,
		"a", 1, BoolArg(true, SQLite), TimeText(now)); err != nil {
		t.Fatalf("insert a: %v", err)
	}

	rows, err := db.Query(ctx, `SELECT n, active, created FROM smoke WHERE id = ?`, "a")
	if err != nil {
		t.Fatalf("query a: %v", err)
	}
	var n, active int64
	var created string
	if !rows.Next() {
		t.Fatal("row a not found")
	}
	if err := rows.Scan(&n, &active, &created); err != nil {
		t.Fatalf("scan a: %v", err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	_ = rows.Close()
	if n != 1 || active != 1 {
		t.Fatalf("row a = %d/%d, want 1/1", n, active)
	}
	parsed, err := ParseTimeText(created)
	if err != nil {
		t.Fatalf("parse created: %v", err)
	}
	if !parsed.Equal(now) {
		t.Fatalf("created = %v, want %v", parsed, now)
	}

	// Atomic commit: the callback receives the neutral tx.Tx and runs through
	// the same auto-rebinding face.
	boom := errors.New("boom")
	if err := db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx,
			`INSERT INTO smoke (id, n, active, created) VALUES (?, ?, ?, ?)`,
			"b", 2, BoolArg(false, SQLite), TimeText(now))
		return err
	}); err != nil {
		t.Fatalf("atomic commit: %v", err)
	}

	// Atomic rollback: a callback error rolls the transaction back, so row c
	// must be absent while committed row b remains.
	if err := db.Atomic(ctx, func(txn tx.Tx) error {
		_, _ = txn.Exec(ctx,
			`INSERT INTO smoke (id, n, active, created) VALUES (?, ?, ?, ?)`,
			"c", 3, BoolArg(true, SQLite), TimeText(now))
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("atomic rollback err = %v, want boom", err)
	}

	count := func(id string) int64 {
		rows, err := db.Query(ctx, `SELECT COUNT(*) FROM smoke WHERE id = ?`, id)
		if err != nil {
			t.Fatalf("query count %s: %v", id, err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatalf("count row %s not found", id)
		}
		var count int64
		if err := rows.Scan(&count); err != nil {
			t.Fatalf("scan count %s: %v", id, err)
		}
		return count
	}
	if got := count("b"); got != 1 {
		t.Fatalf("committed row b count = %d, want 1", got)
	}
	if got := count("c"); got != 0 {
		t.Fatalf("rolled-back row c count = %d, want 0", got)
	}
}

func TestBoolArg(t *testing.T) {
	cases := []struct {
		name string
		d    Dialect
		v    bool
		want any
	}{
		{"postgres true", Postgres, true, true},
		{"postgres false", Postgres, false, false},
		{"sqlite true", SQLite, true, int64(1)},
		{"sqlite false", SQLite, false, int64(0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BoolArg(tc.v, tc.d); got != tc.want {
				t.Fatalf("BoolArg(%v, %q) = %v, want %v", tc.v, tc.d, got, tc.want)
			}
		})
	}
}

func TestBoolDecode(t *testing.T) {
	cases := []struct {
		name    string
		in      any
		want    bool
		wantErr bool
	}{
		{"bool true", true, true, false},
		{"bool false", false, false, false},
		{"int64 one", int64(1), true, false},
		{"int64 zero", int64(0), false, false},
		{"int64 non-zero", int64(7), true, false},
		{"int one", int(1), true, false},
		{"int32 zero", int32(0), false, false},
		{"bytes one", []byte("1"), true, false},
		{"bytes false", []byte("false"), false, false},
		{"string true", "true", true, false},
		{"string t", "t", true, false},
		{"string one", "1", true, false},
		{"string zero", "0", false, false},
		{"string f", "f", false, false},
		{"string false", "false", false, false},
		{"string empty", "", false, false},
		{"string upper TRUE", "TRUE", true, false},
		{"invalid string", "yes", false, true},
		{"nil", nil, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BoolDecode(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("BoolDecode(%v) = %v, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("BoolDecode(%v) error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("BoolDecode(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestTimeTextAndNullableTime(t *testing.T) {
	if got := TimeText(time.Time{}); got != "" {
		t.Fatalf("TimeText zero = %q, want empty", got)
	}
	if got := NullableTime(time.Time{}); got != nil {
		t.Fatalf("NullableTime zero = %v, want nil", got)
	}

	now := time.Date(2026, 12, 19, 12, 30, 45, 123456789, time.UTC)
	text := TimeText(now)
	parsed, err := ParseTimeText(text)
	if err != nil {
		t.Fatalf("round-trip parse: %v", err)
	}
	if !parsed.Equal(now) {
		t.Fatalf("round-trip = %v, want %v", parsed, now)
	}

	nullable := NullableTime(now)
	if nullable == nil {
		t.Fatal("NullableTime non-zero = nil")
	}
	parsed, err = ParseTimeText(nullable.(string))
	if err != nil {
		t.Fatalf("nullable parse: %v", err)
	}
	if !parsed.Equal(now) {
		t.Fatalf("nullable round-trip = %v, want %v", parsed, now)
	}
}

func TestParseTimeTextFormats(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	halfSecond := time.Date(2026, 12, 19, 12, 0, 0, 500000000, time.UTC)
	cases := []struct {
		name string
		raw  string
		want time.Time
	}{
		{"empty", "", time.Time{}},
		{"whitespace", "   ", time.Time{}},
		{"rfc3339nano variable", "2026-12-19T12:00:00.5Z", halfSecond},
		{"fixed nine digits", "2026-12-19T12:00:00.000000000Z", now},
		{"fixed three digits", "2026-12-19T12:00:00.000Z", now},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseTimeText(tc.raw)
			if err != nil {
				t.Fatalf("ParseTimeText(%q) error: %v", tc.raw, err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("ParseTimeText(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}

	if _, err := ParseTimeText("not-a-timestamp"); err == nil {
		t.Fatal("expected unparsable timestamp error")
	}
}

func TestEscapeLike(t *testing.T) {
	cases := map[string]string{
		"plain":      "plain",
		"percent":    "100%",
		"underscore": "a_b",
		"backslash":  `a\b`,
		"all":        `100%_x\`,
	}
	want := map[string]string{
		"plain":      "plain",
		"percent":    `100\%`,
		"underscore": `a\_b`,
		"backslash":  `a\\b`,
		"all":        `100\%\_x\\`,
	}
	for name, in := range cases {
		if got := EscapeLike(in); got != want[name] {
			t.Fatalf("EscapeLike(%q) = %q, want %q", in, got, want[name])
		}
	}
}

func TestLockRow(t *testing.T) {
	stmt := "SELECT * FROM seals WHERE id = ?"
	if got := LockRow(stmt, Postgres); got != " FOR UPDATE" {
		t.Fatalf("LockRow postgres = %q, want %q", got, " FOR UPDATE")
	}
	if got := LockRow(stmt, SQLite); got != "" {
		t.Fatalf("LockRow sqlite = %q, want empty", got)
	}
	// Idempotent: a statement already ending in FOR UPDATE does not get a
	// second suffix.
	if got := LockRow(stmt+" FOR UPDATE", Postgres); got != "" {
		t.Fatalf("LockRow idempotent = %q, want empty", got)
	}
}

func TestTimeAfterBefore(t *testing.T) {
	cases := []struct {
		name   string
		column string
		d      Dialect
		after  string
		before string
	}{
		{
			name:   "postgres",
			column: "expires_at",
			d:      Postgres,
			after:  "(expires_at)::timestamptz > (?::timestamptz)",
			before: "(expires_at)::timestamptz < (?::timestamptz)",
		},
		{
			name:   "sqlite",
			column: "expires_at",
			d:      SQLite,
			after:  "julianday(expires_at) > julianday(?)",
			before: "julianday(expires_at) < julianday(?)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TimeAfter(tc.column, tc.d); got != tc.after {
				t.Fatalf("TimeAfter = %q, want %q", got, tc.after)
			}
			if got := TimeBefore(tc.column, tc.d); got != tc.before {
				t.Fatalf("TimeBefore = %q, want %q", got, tc.before)
			}
		})
	}
}

func TestIsUniqueViolationDelegates(t *testing.T) {
	if IsUniqueViolation(nil) {
		t.Fatal("IsUniqueViolation(nil) = true, want false")
	}
}
