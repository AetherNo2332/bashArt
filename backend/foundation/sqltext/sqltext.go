// Package sqltext holds the pure SQL text vocabulary shared by capability
// stores: the two supported dialects, portable placeholder rebinding and the
// IN(...) placeholder list. It has no driver, no database/sql and no IO, so it
// stays a neutral foundation protocol rather than a capability or adapter.
package sqltext

import (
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
