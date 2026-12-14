// Package query holds the pure SQL-building helpers of the audit store:
// placeholder rebinding, the WHERE clause, the LIMIT/OFFSET window and the
// metadata codec.
package query

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"bashart/backend/capability/audit/api"
)

// ErrInvalidMetadata marks a metadata_json column that is not a JSON object.
// A corrupt ledger row is reported, never read back as an empty map.
var ErrInvalidMetadata = errors.New("audit/store: metadata_json is not a JSON object")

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

// Where builds the filter clause and its ordered arguments.
func Where(filter api.Filter) (string, []any) {
	var (
		clauses []string
		args    []any
	)
	add := func(column, value string) {
		if value == "" {
			return
		}
		clauses = append(clauses, column+" = ?")
		args = append(args, value)
	}
	add("actor_user_id", filter.ActorUserID)
	add("action", filter.Action)
	add("target_type", filter.TargetType)
	add("target_id", filter.TargetID)
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// Window turns the filter's page request into the two integers bound to
// LIMIT/OFFSET. The port must never emit LIMIT 0 (silently empty page) or a
// negative value: SQLite reads LIMIT -1 as "no limit at all" while PostgreSQL
// rejects it, so an un-normalised window makes the two deployments disagree.
// journal owns the strict validation that rejects such a filter; here the
// adapter stays total and fails closed (a page never exceeds the hard cap).
func Window(filter api.Filter) (limit, offset int64) {
	limit = int64(filter.Limit)
	if limit <= 0 {
		limit = int64(api.DefaultPageLimit)
	}
	if limit > int64(api.MaxPageLimit) {
		limit = int64(api.MaxPageLimit)
	}
	offset = int64(filter.Offset)
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// MetadataJSON serialises metadata deterministically (nil stays an empty object).
func MetadataJSON(metadata map[string]string) (string, error) {
	if len(metadata) == 0 {
		return "{}", nil
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// DecodeMetadata parses the stored JSON object. An empty or non-object column is
// corruption, not "no metadata": the writer always stores at least "{}", so the
// read path reports it instead of folding it into a zero value.
func DecodeMetadata(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: column is empty", ErrInvalidMetadata)
	}
	if !strings.HasPrefix(trimmed, "{") {
		return nil, fmt.Errorf("%w: column is %q", ErrInvalidMetadata, trimmed)
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidMetadata, err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}
