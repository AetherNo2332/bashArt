// Package query holds the pure SQL-building helpers of the billing store: money
// encoding and the WHERE fragments. Time encoding/parsing, boolean binding and
// row-lock clauses belong to foundation/sqldb, which this store's injected
// handle owns; the package keeps no local dialect copy. It knows nothing about
// a live database.
package query

import (
	"bashart/backend/foundation/sqltext"
)

// Money encodes a microcredit amount for a BIGINT column. The schema is BIGINT;
// the value is already int64 at this boundary, so the helper is a pass-through.
func Money(amount int64) (int64, error) {
	return amount, nil
}

// FromInt64 decodes a stored amount.
func FromInt64(value int64) int64 {
	return value
}

// MoneyPtr encodes a nullable microcredit amount for a BIGINT NULL column. A
// nil amount means the line is unknown (not configured) and binds NULL.
func MoneyPtr(amount *int64) (*int64, error) {
	return amount, nil
}

// FromInt64Ptr decodes a nullable stored amount. A nil stored pointer means
// the line is unknown and maps to a nil *int64, never to a zero amount.
func FromInt64Ptr(value *int64) *int64 {
	return value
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
