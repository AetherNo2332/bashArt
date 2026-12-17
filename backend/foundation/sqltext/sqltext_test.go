package sqltext

import (
	"errors"
	"fmt"
	"testing"
)

func TestRebind(t *testing.T) {
	cases := []struct {
		name      string
		statement string
		dialect   string
		want      string
	}{
		{name: "postgres", statement: "SELECT 1 WHERE a = ? AND b = ?", dialect: "postgres", want: "SELECT 1 WHERE a = $1 AND b = $2"},
		{name: "sqlite keeps question marks", statement: "SELECT 1 WHERE a = ?", dialect: "sqlite", want: "SELECT 1 WHERE a = ?"},
		{name: "empty dialect keeps question marks", statement: "SELECT 1 WHERE a = ?", dialect: "", want: "SELECT 1 WHERE a = ?"},
		{name: "no placeholders", statement: "SELECT 1", dialect: "postgres", want: "SELECT 1"},
		{name: "empty statement", statement: "", dialect: "postgres", want: ""},
		{
			name:      "upsert keeps the conflict target intact",
			statement: "VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET a = excluded.a",
			dialect:   "postgres",
			want:      "VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET a = excluded.a",
		},
		{
			name:      "literal question mark is rewritten (lexical contract)",
			statement: "SELECT '?' AS literal",
			dialect:   "postgres",
			want:      "SELECT '$1' AS literal",
		},
		{name: "typed postgres constant", statement: "SELECT ?", dialect: string(Postgres), want: "SELECT $1"},
		{name: "typed sqlite constant", statement: "SELECT ?", dialect: string(SQLite), want: "SELECT ?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Rebind(tc.statement, tc.dialect); got != tc.want {
				t.Fatalf("Rebind(%q, %q) = %q, want %q", tc.statement, tc.dialect, got, tc.want)
			}
		})
	}
}

func TestPlaceholders(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{-1, ""},
		{0, ""},
		{1, "?"},
		{3, "?, ?, ?"},
	}
	for _, tc := range cases {
		if got := Placeholders(tc.in); got != tc.want {
			t.Fatalf("Placeholders(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// pgLikeError models the structured contract of pgconn.PgError without
// importing the driver: SQLSTATE via SQLState().
type pgLikeError struct {
	state string
	msg   string
}

func (e *pgLikeError) Error() string    { return e.msg }
func (e *pgLikeError) SQLState() string { return e.state }

// sqliteLikeError models the structured contract of modernc.org/sqlite's
// *sqlite.Error without importing the driver: the extended result code via
// Code().
type sqliteLikeError struct {
	code int
	msg  string
}

func (e *sqliteLikeError) Error() string { return e.msg }
func (e *sqliteLikeError) Code() int     { return e.code }

func TestIsUniqueViolation(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "plain error", err: errors.New("UNIQUE constraint failed: users.email"), want: false},
		{name: "pg unique_violation", err: &pgLikeError{state: "23505", msg: "duplicate key value violates unique constraint"}, want: true},
		{name: "pg wrapped unique_violation", err: fmt.Errorf("insert user: %w", &pgLikeError{state: "23505", msg: "duplicate"}), want: true},
		{name: "pg foreign_key_violation", err: &pgLikeError{state: "23503", msg: "violates foreign key constraint"}, want: false},
		{name: "pg check_violation", err: &pgLikeError{state: "23514", msg: "violates check constraint"}, want: false},
		{name: "sqlite unique", err: &sqliteLikeError{code: 2067, msg: "UNIQUE constraint failed: users.email"}, want: true},
		{name: "sqlite primary key", err: &sqliteLikeError{code: 1555, msg: "UNIQUE constraint failed: users.id"}, want: true},
		{name: "sqlite wrapped unique", err: fmt.Errorf("insert identity: %w", &sqliteLikeError{code: 2067, msg: "UNIQUE constraint failed"}), want: true},
		{name: "sqlite not null", err: &sqliteLikeError{code: 1299, msg: "NOT NULL constraint failed: users.email"}, want: false},
		{name: "sqlite check", err: &sqliteLikeError{code: 275, msg: "CHECK constraint failed: users"}, want: false},
		{name: "sqlite foreign key", err: &sqliteLikeError{code: 787, msg: "FOREIGN KEY constraint failed"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsUniqueViolation(tc.err); got != tc.want {
				t.Fatalf("IsUniqueViolation(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
