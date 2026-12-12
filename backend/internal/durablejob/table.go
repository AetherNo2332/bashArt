package durablejob

import (
	"fmt"
	"regexp"
	"strings"
)

var identifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ValidateTable checks identifiers and lifecycle mappings before any SQL runs.
func ValidateTable(table Table) error {
	if err := validateIdentifier("table", table.Name); err != nil {
		return err
	}
	required := []struct {
		label string
		value string
	}{
		{"id", table.Columns.ID},
		{"status", table.Columns.Status},
		{"attempts", table.Columns.Attempts},
		{"lease_owner", table.Columns.LeaseOwner},
		{"lease_expires_at", table.Columns.LeaseExpiresAt},
		{"claim_token", table.Columns.ClaimToken},
		{"claim_epoch", table.Columns.ClaimEpoch},
		{"updated_at", table.Columns.UpdatedAt},
	}
	seen := map[string]string{}
	for _, field := range required {
		if err := addColumn(seen, field.label, field.value, true); err != nil {
			return err
		}
	}
	optional := []struct {
		label string
		value string
	}{
		{"next_attempt_at", table.Columns.NextAttemptAt},
		{"finished_at", table.Columns.FinishedAt},
		{"last_error_code", table.Columns.LastErrorCode},
		{"last_error", table.Columns.LastError},
	}
	for _, field := range optional {
		if err := addColumn(seen, field.label, field.value, false); err != nil {
			return err
		}
	}
	if err := validateStatuses(table.Statuses); err != nil {
		return err
	}
	if len(table.OrderBy) == 0 {
		return fmt.Errorf("%w: order_by is required", ErrInvalidTable)
	}
	for _, term := range table.OrderBy {
		if _, _, err := parseOrderTerm(term); err != nil {
			return err
		}
	}
	return nil
}

func addColumn(seen map[string]string, label, value string, required bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("%w: column %s is required", ErrInvalidTable, label)
		}
		return nil
	}
	if err := validateIdentifier("column "+label, value); err != nil {
		return err
	}
	if previous, exists := seen[value]; exists {
		return fmt.Errorf("%w: column %q is used by both %s and %s", ErrInvalidTable, value, previous, label)
	}
	seen[value] = label
	return nil
}

func validateStatuses(statuses Statuses) error {
	if len(statuses.Claimable) == 0 {
		return fmt.Errorf("%w: claimable statuses are required", ErrInvalidTable)
	}
	if statuses.Running == "" {
		return fmt.Errorf("%w: running status is required", ErrInvalidTable)
	}
	if statuses.Retry == "" {
		return fmt.Errorf("%w: retry status is required", ErrInvalidTable)
	}
	claimable := map[string]bool{}
	for _, status := range statuses.Claimable {
		if err := validateStatus("claimable", status); err != nil {
			return err
		}
		if claimable[status] {
			return fmt.Errorf("%w: duplicate claimable status %q", ErrInvalidTable, status)
		}
		claimable[status] = true
	}
	for label, status := range map[string]string{
		"running":   statuses.Running,
		"retry":     statuses.Retry,
		"succeeded": statuses.Succeeded,
		"failed":    statuses.Failed,
		"cancelled": statuses.Cancelled,
	} {
		if status == "" {
			continue
		}
		if err := validateStatus(label, status); err != nil {
			return err
		}
	}
	if claimable[statuses.Running] {
		return fmt.Errorf("%w: running status %q must not be claimable", ErrInvalidTable, statuses.Running)
	}
	if !claimable[statuses.Retry] {
		return fmt.Errorf("%w: retry status %q must be claimable", ErrInvalidTable, statuses.Retry)
	}
	terminals := []string{statuses.Succeeded, statuses.Failed, statuses.Cancelled}
	seen := map[string]bool{}
	for _, status := range terminals {
		if status == "" {
			continue
		}
		if seen[status] {
			return fmt.Errorf("%w: duplicate terminal status %q", ErrInvalidTable, status)
		}
		seen[status] = true
		if claimable[status] || status == statuses.Running || status == statuses.Retry {
			return fmt.Errorf("%w: terminal status %q overlaps a non-terminal status", ErrInvalidTable, status)
		}
	}
	return nil
}

func validateStatus(label, status string) error {
	if !identifierPattern.MatchString(status) {
		return fmt.Errorf("%w: invalid %s status %q", ErrInvalidTable, label, status)
	}
	return nil
}

func validateIdentifier(label, value string) error {
	if !identifierPattern.MatchString(value) {
		return fmt.Errorf("%w: invalid %s %q", ErrInvalidTable, label, value)
	}
	return nil
}

func quoteIdentifier(value string) string {
	return `"` + value + `"`
}

func parseOrderTerm(term string) (string, string, error) {
	fields := strings.Fields(term)
	if len(fields) == 0 || len(fields) > 2 {
		return "", "", fmt.Errorf("%w: invalid order term %q", ErrInvalidTable, term)
	}
	column := fields[0]
	if err := validateIdentifier("order column", column); err != nil {
		return "", "", err
	}
	direction := "ASC"
	if len(fields) == 2 {
		switch strings.ToLower(fields[1]) {
		case "asc":
			direction = "ASC"
		case "desc":
			direction = "DESC"
		default:
			return "", "", fmt.Errorf("%w: invalid order direction %q", ErrInvalidTable, fields[1])
		}
	}
	return quoteIdentifier(column), direction, nil
}

func coreColumns(table Table) map[string]bool {
	core := map[string]bool{"created_at": true}
	for _, column := range []string{
		table.Columns.ID,
		table.Columns.Status,
		table.Columns.Attempts,
		table.Columns.NextAttemptAt,
		table.Columns.LeaseOwner,
		table.Columns.LeaseExpiresAt,
		table.Columns.ClaimToken,
		table.Columns.ClaimEpoch,
		table.Columns.UpdatedAt,
		table.Columns.FinishedAt,
		table.Columns.LastErrorCode,
		table.Columns.LastError,
	} {
		if column != "" {
			core[column] = true
		}
	}
	return core
}

func validateAssignments(table Table, fields []Assignment) error {
	core := coreColumns(table)
	seen := map[string]bool{}
	for _, field := range fields {
		if err := validateIdentifier("assignment column", field.Column); err != nil {
			return err
		}
		if core[field.Column] {
			return fmt.Errorf("%w: assignment cannot write core column %q", ErrInvalidTable, field.Column)
		}
		if seen[field.Column] {
			return fmt.Errorf("%w: duplicate assignment column %q", ErrInvalidTable, field.Column)
		}
		seen[field.Column] = true
	}
	return nil
}

func assignmentsMap(fields []Assignment) map[string]any {
	updates := make(map[string]any, len(fields))
	for _, field := range fields {
		updates[field.Column] = field.Value
	}
	return updates
}
