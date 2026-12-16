package store

import (
	"strings"
	"testing"
)

// The fenced read takes a row lock only on PostgreSQL. SQLite has no row locks
// and must never receive FOR UPDATE; the placeholder style is the dialect one.
func TestDialect_ExecutionReadLocksOnlyOnPostgres(t *testing.T) {
	sqlite := &S{dialect: SQLite}
	if got := sqlite.executionSelect(true); strings.Contains(got, "FOR UPDATE") ||
		!strings.Contains(got, "WHERE t.id = ?") || strings.Contains(got, "$1") {
		t.Fatalf("sqlite execution select = %s", got)
	}
	pg := &S{dialect: Postgres}
	if got := pg.executionSelect(true); !strings.Contains(got, "FOR UPDATE") ||
		!strings.Contains(got, "WHERE t.id = $1") || strings.Contains(got, "?") {
		t.Fatalf("postgres locked execution select = %s", got)
	}
	if got := pg.executionSelect(false); strings.Contains(got, "FOR UPDATE") {
		t.Fatalf("postgres unlocked execution select took a lock: %s", got)
	}
}

// Stored timestamps are variable-width RFC3339Nano text: string comparison is
// wrong, so each dialect must parse them with its native timestamp function.
func TestDialect_TimestampComparisonUsesNativeParser(t *testing.T) {
	sqlite := &S{dialect: SQLite}
	pg := &S{dialect: Postgres}
	if got := sqlite.timeAfter("b.grant_expires_at"); strings.Contains(got, "timestamptz") ||
		!strings.Contains(got, "julianday(b.grant_expires_at)") {
		t.Fatalf("sqlite timeAfter = %s", got)
	}
	if got := sqlite.timeBefore("t.lease_expires_at"); strings.Contains(got, "timestamptz") ||
		!strings.Contains(got, "julianday(t.lease_expires_at) < julianday(?)") {
		t.Fatalf("sqlite timeBefore = %s", got)
	}
	if got := pg.timeAfter("b.grant_expires_at"); !strings.Contains(got, "::timestamptz") ||
		strings.Contains(got, "julianday") {
		t.Fatalf("postgres timeAfter = %s", got)
	}
	if got := pg.timeBefore("t.lease_expires_at"); !strings.Contains(got, "::timestamptz") ||
		!strings.Contains(got, "<") || strings.Contains(got, "julianday") {
		t.Fatalf("postgres timeBefore = %s", got)
	}
}
