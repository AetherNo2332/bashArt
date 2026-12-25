// Package query holds the pure SQL-building helpers of the billing store: money
// encoding and the WHERE fragments. Time encoding/parsing, boolean binding and
// row-lock clauses belong to foundation/sqldb, which this store's injected
// handle owns; the package keeps no local dialect copy. It knows nothing about
// a live database.
package query

import (
	"fmt"
	"math/big"

	"bashart/backend/foundation/sqltext"
)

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

// MoneyPtr encodes a nullable microcredit amount for a BIGINT NULL column. A
// nil amount means the line is unknown (not configured) and binds NULL; a
// non-nil amount that does not fit BIGINT is a programming error rather than a
// silent truncation.
func MoneyPtr(amount *big.Int) (*int64, error) {
	if amount == nil {
		return nil, nil
	}
	if !amount.IsInt64() {
		return nil, fmt.Errorf("billing/store: amount %s does not fit in BIGINT", amount.String())
	}
	value := amount.Int64()
	return &value, nil
}

// FromInt64Ptr decodes a nullable stored amount. A nil stored pointer means
// the line is unknown and maps to a nil *big.Int, never to a zero amount.
func FromInt64Ptr(value *int64) *big.Int {
	if value == nil {
		return nil
	}
	out := new(big.Int).SetInt64(*value)
	return out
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
