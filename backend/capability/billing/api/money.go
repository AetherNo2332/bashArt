package api

import "math"

// MaxMicrocredits is the signed BIGINT ceiling for one microcredit amount in the
// billing capability: the full int64 range bound, mirroring the underlying
// credit_accounts / credit_ledger_entries column type. It replaces the old
// big.Int's implicit unbounded semantics: any amount above this bound fails
// closed instead of wrapping or being silently truncated. Per-order, per-grant
// and per-top-up business ceilings are enforced where they apply; this constant
// only bounds the int64 representation itself.
//
// Money in this capability is always int64 microcredits: no big.Int, no
// float64, no bridge to another precision. The boundary checkers and the
// checked addition live in the shared money axis (`pricing`), because a
// capability api/ contract surface exposes only interfaces, DTOs, constants
// and error sentinels (arch G1).
const MaxMicrocredits = math.MaxInt64
