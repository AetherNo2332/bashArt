// Package query holds the pure SQL-building helpers of the payment store: money
// encoding only. Time encoding/parsing, boolean binding, row-lock fragments and
// LIKE escaping belong to foundation/sqldb, which this store's injected handle
// owns; the package keeps no local dialect copy. It knows nothing about a live
// database.
package query

import (
	"fmt"
	"math/big"
)

// Money encodes a microcredit amount for a BIGINT column. The capability is
// big.Int internally; the schema is BIGINT, so an amount that does not fit is a
// programming error rather than a silent truncation.
func Money(amount big.Int) (int64, error) {
	if !amount.IsInt64() {
		return 0, fmt.Errorf("payment/store: amount %s does not fit in BIGINT", amount.String())
	}
	return amount.Int64(), nil
}

// FromInt64 decodes a stored amount.
func FromInt64(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}
