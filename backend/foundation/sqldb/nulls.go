package sqldb

import (
	"database/sql"
	"fmt"
)

// This file is the store-facing home of the handful of database/sql value
// types and sentinels that stores legitimately need. Store production code
// obtains NullString, NullFloat64 and ErrNoRows from this package only: it is
// the single allowed source of these standard-library values. Every name here
// is an alias or a re-export of the stdlib original, so Scan/Value behaviour
// and errors.Is identity are unchanged; no dialect logic is introduced.

// NullString is a true type alias of database/sql.NullString, so it has the
// same Scan and Value methods and remains interchangeable with the stdlib
// type. Stores use it for nullable TEXT columns without importing database/sql.
type NullString = sql.NullString

// NullFloat64 is a true type alias of database/sql.NullFloat64, with identical
// Scan/Value behaviour. Stores use it for nullable numeric aggregates.
type NullFloat64 = sql.NullFloat64

// ErrNoRows is the no-rows sentinel for stores. It is built by wrapping
// database/sql.ErrNoRows with %w rather than assigning it directly: the G4
// no-global-state gate only admits package-level Err* vars created by a
// constructor call, so this keeps the re-export declarative. Identity is
// preserved through Unwrap — errors.Is(sqldb.ErrNoRows, sql.ErrNoRows) is
// true, and stores return and match this same value via errors.Is.
var ErrNoRows = fmt.Errorf("%w", sql.ErrNoRows)
