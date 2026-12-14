// Package query holds the pure SQL-building helpers of the policysettings store:
// placeholder rebinding for Postgres and the IN(...) placeholder list. No state,
// no IO, table-driven testable.
package query

import (
	"strconv"
	"strings"
)

// Rebind converts portable `?` placeholders to Postgres `$n`. SQLite keeps `?`.
func Rebind(statement, dialect string) string {
	if dialect != "postgres" {
		return statement
	}
	var out strings.Builder
	out.Grow(len(statement) + 8)
	n := 1
	for i := 0; i < len(statement); i++ {
		if statement[i] != '?' {
			out.WriteByte(statement[i])
			continue
		}
		out.WriteByte('$')
		out.WriteString(strconv.Itoa(n))
		n++
	}
	return out.String()
}

// Placeholders renders the comma separated `?, ?, ?` list of one IN(...) clause.
// It returns "" for a non-positive count so a caller can never emit `IN ()`.
func Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(n * 2)
	for i := 0; i < n; i++ {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteByte('?')
	}
	return out.String()
}
