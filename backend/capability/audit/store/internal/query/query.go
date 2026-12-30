// Package query holds the pure SQL-building helpers of the audit store: the
// WHERE clause, the LIMIT/OFFSET window and the metadata codec. Placeholder
// rebinding is the foundation/sqldb runtime's job, not a local copy.
package query

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/sqldb"
)

// ErrInvalidMetadata marks a metadata_json column that is not a JSON object.
// A corrupt ledger row is reported, never read back as an empty map.
var ErrInvalidMetadata = errors.New("audit/store: metadata_json is not a JSON object")

// timestampLayout matches the fixed-width nine-digit layout the store writes,
// so range bounds compare lexically against the stored text the same way the
// ORDER BY clause does. See the timestamp comment in capability/audit/store.
const timestampLayout = "2006-01-02T15:04:05.000000000Z07:00"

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
	add("reason", filter.Reason)

	// Metadata fingerprint filters match the stored JSON object with a bounded
	// substring match; the metadata writer escapes keys and values the same way.
	// The key/value portions are LIKE-escaped so a wildcard in a filter matches
	// literally; the surrounding `%` wildcards are the intentional substring
	// match. The clause carries ESCAPE '\' to pair with sqldb.EscapeLike.
	addMetadata := func(key, value string) {
		if value == "" {
			return
		}
		clauses = append(clauses, "metadata_json LIKE ? ESCAPE '\\'")
		args = append(args, `%"`+sqldb.EscapeLike(key)+`":"`+sqldb.EscapeLike(value)+`"%`)
	}
	addMetadata(api.MetadataResult, filter.Result)
	addMetadata(api.MetadataIP, filter.IP)
	addMetadata(api.MetadataUserAgent, filter.UserAgent)
	addMetadata(api.MetadataSessionRef, filter.SessionRef)
	addMetadata(api.MetadataMethod, filter.Method)

	// Keyword is a substring match over the append-time snapshot columns and
	// the summary. The keyword itself is LIKE-escaped so a wildcard matches
	// literally; the surrounding '%' wildcards are the intentional substring
	// match. The snapshot columns are read-side redundancy: this arm never
	// joins another domain's user table.
	if filter.Keyword != "" {
		like := `%` + sqldb.EscapeLike(filter.Keyword) + `%`
		clauses = append(clauses,
			"(snapshot_username LIKE ? ESCAPE '\\' OR snapshot_display_name LIKE ? ESCAPE '\\' OR snapshot_account LIKE ? ESCAPE '\\' OR summary LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like, like)
	}

	if !filter.From.IsZero() {
		clauses = append(clauses, "created_at >= ?")
		args = append(args, filter.From.UTC().Format(timestampLayout))
	}
	if !filter.To.IsZero() {
		clauses = append(clauses, "created_at <= ?")
		args = append(args, filter.To.UTC().Format(timestampLayout))
	}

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
