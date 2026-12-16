// Package query holds the pure SQL-building helpers of the billing store:
// money/time encoding, boolean binding and the WHERE fragments. Placeholder
// rebinding and dialect names are the shared foundation/sqltext vocabulary, not
// local copies. It knows nothing about a live database.
package query

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
)

// LockClause is the Postgres row-lock suffix of a critical read. SQLite has no
// row-level locking (a write transaction already serializes), so the clause is
// never rendered for it.
const LockClause = " FOR UPDATE"

// LockRow renders the statement of a critical read in full: placeholders are
// rebound for the dialect and, on Postgres only, the row-lock clause is
// appended. One function covers both halves so a test can assert the exact
// statement a dialect receives; SQLite must never see FOR UPDATE (it has no row
// locks, and a write transaction is already serialized by the database lock).
func LockRow(statement, dialect string) string {
	rebound := sqltext.Rebind(statement, dialect)
	if dialect != string(sqltext.Postgres) {
		return rebound
	}
	return rebound + LockClause
}

// Money encodes a microcredit amount for a BIGINT column. The capability is
// big.Int internally; the schema is BIGINT, so an amount that does not fit is a
// programming error rather than a silent truncation.
func Money(amount big.Int) (int64, error) {
	if !amount.IsInt64() {
		return 0, fmt.Errorf("billing/store: amount %s does not fit in BIGINT", amount.String())
	}
	return amount.Int64(), nil
}

// FromInt64 decodes a stored amount.
func FromInt64(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// Time encodes a timestamp as RFC3339Nano text (the schema stores TEXT).
func Time(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// ParseTime decodes a stored timestamp; an empty or NULL ("" after COALESCE)
// column is the zero time.
func ParseTime(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

// Bool encodes a boolean for the active dialect.
func Bool(value bool, dialect string) any {
	if dialect == string(sqltext.Postgres) {
		if value {
			return "TRUE"
		}
		return "FALSE"
	}
	if value {
		return int64(1)
	}
	return int64(0)
}

// In builds an `IN (?, ?, ...)` clause. An empty list yields a clause that
// matches nothing, which is the safe reading of "filter on these types".
func In(column string, count int) (string, []any) {
	if count <= 0 {
		return "1 = 0", nil
	}
	return column + " IN (" + sqltext.Placeholders(count) + ")", nil
}

// AnyArgs returns the raw arguments of a []string for an IN clause.
func AnyArgs(values []string) []any {
	args := make([]any, len(values))
	for i, value := range values {
		args[i] = value
	}
	return args
}
