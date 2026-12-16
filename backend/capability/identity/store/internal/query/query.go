// Package query holds the pure SQL helpers of the identity store: placeholder
// rebinding, the fixed-width timestamp codec and the boolean decoder.
package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Layout is the fixed-width UTC timestamp format. Fixed width means
// lexicographic order equals chronological order, so expires_at bounds can be
// compared in SQL as text.
const Layout = "2006-01-02T15:04:05.000Z"

// Rebind converts portable `?` placeholders to Postgres `$n`. SQLite keeps `?`.
func Rebind(statement, dialect string) string {
	if dialect != "postgres" {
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

// Time renders a timestamp for a TEXT column (zero time becomes the empty
// string, which the column stores as "").
func Time(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(Layout)
}

// NullableTime renders a timestamp for a nullable TEXT column: zero becomes SQL
// NULL, so absence is distinguishable from the zero instant.
func NullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(Layout)
}

// ParseTime reads a timestamp column back. An empty value is the zero time.
func ParseTime(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(Layout, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("identity/store: unparsable timestamp %q", raw)
	}
	return parsed.UTC(), nil
}

// Bool decodes a boolean column that may arrive as bool, integer or text.
func Bool(value any) (bool, error) {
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
		return Bool(string(v))
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "t", "true":
			return true, nil
		case "0", "f", "false", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("identity/store: unparsable boolean %v", value)
}

// BoolInt renders a boolean as 0/1 for SQLite.
func BoolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// BoolParam renders a boolean for the active SQL dialect. PostgreSQL boolean
// columns reject an integer bind ("cannot find encode plan for bool"), so PG
// receives a native bool; SQLite keeps its 0/1 affinity.
func BoolParam(value bool, dialect string) any {
	if dialect == "postgres" {
		return value
	}
	return BoolInt(value)
}
