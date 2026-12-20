package sqldb

import (
	"errors"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
)

// BoolArg binds a boolean for the active dialect. PostgreSQL boolean
// columns reject an integer bind, so PG receives a native bool; SQLite keeps
// its 0/1 affinity and receives int64 0 or 1.
func BoolArg(value bool, d Dialect) any {
	if d == sqltext.Postgres {
		return value
	}
	if value {
		return int64(1)
	}
	return int64(0)
}

// BoolDecode reads a boolean column that may arrive as a bool, an integer
// (int64/int32/int), bytes or text. The accepted text values are "1", "t",
// "true" (true) and "0", "f", "false", "" (false), matched case-insensitively
// after trimming. Anything else returns an error; nil returns an error.
func BoolDecode(value any) (bool, error) {
	switch v := value.(type) {
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case int32:
		return v != 0, nil
	case int:
		return v != 0, nil
	case []byte:
		return BoolDecode(string(v))
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "t", "true":
			return true, nil
		case "0", "f", "false", "":
			return false, nil
		}
	}
	return false, errors.New("sqldb: unparsable boolean value")
}

// TimeText renders a timestamp for a TEXT column: non-zero times go out as
// UTC RFC3339Nano (variable width, the majority on-disk layout); the zero
// instant renders as the empty string.
func TimeText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// NullableTime renders a timestamp for a nullable TEXT column: the zero
// instant becomes SQL NULL (nil); a non-zero instant becomes RFC3339Nano
// text.
func NullableTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// timeParseLayouts cover the on-disk timestamp variants found across stores:
// variable-width RFC3339Nano, fixed-width nine-digit nanoseconds and
// fixed-width three-digit milliseconds. RFC3339Nano already accepts the
// fixed-width fractions; the explicit layouts keep the fallback behavior
// explicit.
var timeParseLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.000000000Z07:00",
	"2006-01-02T15:04:05.000Z",
}

// ParseTimeText reads a TEXT timestamp back. An empty or whitespace-only
// value is the zero instant. Accepted formats are RFC3339Nano (variable or
// fixed width), fixed-width nine-digit nanoseconds and fixed-width three-digit
// milliseconds; the result is returned in UTC. An unparseable value returns
// an error.
func ParseTimeText(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	var parsed time.Time
	var err error
	for _, layout := range timeParseLayouts {
		parsed, err = time.Parse(layout, raw)
		if err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, errors.New("sqldb: unparsable timestamp: " + raw)
}

// EscapeLike escapes the LIKE wildcard characters "%", "_" and the escape
// character itself so a caller keyword matches literally inside a `LIKE ?`
// pattern. Pair it with `ESCAPE '\'` in the statement; on both PostgreSQL
// (standard_conforming_strings on) and SQLite the backslash is a literal in
// an ordinary string literal, so no extra string-literal doubling is needed.
func EscapeLike(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '%', '_':
			out.WriteByte('\\')
		}
		out.WriteByte(value[i])
	}
	return out.String()
}

// lockRowSuffix is the PostgreSQL row-lock clause of a critical read.
const lockRowSuffix = " FOR UPDATE"

// LockRow returns the row-lock suffix to append to a critical-read statement.
// PostgreSQL returns " FOR UPDATE"; SQLite has no row-level locking (a
// single-writer write transaction already serializes), so it returns "" and
// the caller decides whether the locked read applies. The statement argument
// lets the helper avoid appending the clause twice when it already ends in
// FOR UPDATE; the returned suffix is trimmed and idempotent.
//
// Caller pattern: build `statement + sqldb.LockRow(statement, d)` and pass
// the whole statement to the handle (Exec/Query applies Rebind once); do not
// Rebind a second time. This helper returns the suffix only and performs no
// Rebind itself.
func LockRow(statement string, d Dialect) string {
	if d != sqltext.Postgres {
		return ""
	}
	trimmed := strings.TrimSpace(statement)
	if strings.HasSuffix(strings.ToUpper(trimmed), "FOR UPDATE") {
		return ""
	}
	return lockRowSuffix
}

// TimeAfter renders the "column later than the bound instant" comparison
// clause for a TEXT timestamp column. PostgreSQL casts the column to
// timestamptz; SQLite parses it with julianday. The placeholder stays `?`,
// and the calling statement supplies the bound instant as its argument.
//
// The column argument must be a constant schema column name (bare name or
// dotted path, letters/digits/underscore only); this helper does not
// interpolate user input into SQL.
func TimeAfter(column string, d Dialect) string {
	if d == sqltext.Postgres {
		return "(" + column + ")::timestamptz > (?::timestamptz)"
	}
	return "julianday(" + column + ") > julianday(?)"
}

// TimeBefore renders the "column earlier than the bound instant" comparison
// clause for a TEXT timestamp column. See TimeAfter for the dialect rules
// and the column-name contract.
func TimeBefore(column string, d Dialect) string {
	if d == sqltext.Postgres {
		return "(" + column + ")::timestamptz < (?::timestamptz)"
	}
	return "julianday(" + column + ") < julianday(?)"
}

// IsUniqueViolation reports whether err is a database uniqueness violation.
// The predicate is owned by foundation/sqltext; this package exposes it
// under one name and keeps a single implementation.
func IsUniqueViolation(err error) bool {
	return sqltext.IsUniqueViolation(err)
}
