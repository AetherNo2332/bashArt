// Package money holds the narrow persistence-side bounds gate for one payment
// microcredit amount. The capability carries microcredits as int64 and the
// schema column is BIGINT; the encode gate fails closed on a negative amount
// or one outside the signed BIGINT range, so a value never reaches the column
// through a silent truncation or wrap.
package money

import (
	"fmt"
	"math"
)

// MaxAmount is the largest microcredit amount a signed BIGINT column can hold:
// the full int64 range ceiling. It mirrors the BIGINT schema bound so a future
// widening cannot silently write an out-of-range value.
const MaxAmount = math.MaxInt64

// Encode validates one microcredit amount before it binds to a BIGINT column.
// The returned value is the bound-ready int64. A negative amount, or one above
// MaxAmount, is refused with an error; there is no silent truncation.
func Encode(amount int64) (int64, error) {
	if amount < 0 {
		return 0, fmt.Errorf("payment/store: microcredit amount %d must not be negative", amount)
	}
	if amount > MaxAmount {
		return 0, fmt.Errorf("payment/store: microcredit amount %d does not fit in BIGINT", amount)
	}
	return amount, nil
}
