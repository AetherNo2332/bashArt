// Package sqltext holds the pure SQL text vocabulary shared by capability
// stores: the two supported dialects, portable placeholder rebinding, the
// IN(...) placeholder list and the structured uniqueness-violation predicate.
// It has no driver, no database/sql and no IO, so it stays a neutral foundation
// protocol rather than a capability or adapter.
package sqltext

import (
	"errors"
	"strconv"
	"strings"
)

// Dialect is the SQL dialect vocabulary used by store adapters and their pure
// query helpers. The concrete database/sql adapter still belongs to each
// store; this package contains only text transformation.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Rebind converts portable `?` placeholders to Postgres `$n`. SQLite (and any
// other value) keeps the statement unchanged. The rewrite is lexical: `?`
// inside a SQL string literal is rewritten too, so callers must not place a
// literal question mark they want preserved in a statement that goes through
// this function.
func Rebind(statement, dialect string) string {
	if dialect != string(Postgres) {
		return statement
	}
	var b strings.Builder
	b.Grow(len(statement) + 8)
	n := 1
	for i := 0; i < len(statement); i++ {
		if statement[i] != '?' {
			b.WriteByte(statement[i])
			continue
		}
		b.WriteByte('$')
		b.WriteString(strconv.Itoa(n))
		n++
	}
	return b.String()
}

// Placeholders renders the comma-separated `?, ?, ?` list of one IN(...)
// clause. A non-positive count yields "" so a caller can never emit `IN ()`.
func Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(n * 3)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('?')
	}
	return b.String()
}

// Driver result codes that mean "a uniqueness constraint was violated". The
// values are the stable parts of the two drivers' public error contracts, not
// text: PostgreSQL reports SQLSTATE 23505 (unique_violation); SQLite reports
// the extended result codes for a UNIQUE index (2067) or a PRIMARY KEY (1555).
const (
	sqlStateUniqueViolation    = "23505"
	sqliteConstraintUnique     = 2067
	sqliteConstraintPrimaryKey = 1555
)

// IsUniqueViolation reports whether err is a database uniqueness violation.
//
// It recognises the drivers through their structured error interfaces
// (pgconn.PgError.SQLState() string and modernc.org/sqlite's Error.Code() int),
// including when the driver error is wrapped. Error text is never inspected:
// a driver message is diagnostic prose, not a contract, and a non-unique
// constraint (NOT NULL, CHECK, FOREIGN KEY) must not be reported as a conflict.
// The predicate stays driver-import-free so the pure foundation package does
// not pull either database driver into its dependency surface.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == sqlStateUniqueViolation {
		return true
	}
	var sqliteErr interface{ Code() int }
	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code() {
		case sqliteConstraintUnique, sqliteConstraintPrimaryKey:
			return true
		}
	}
	return false
}
