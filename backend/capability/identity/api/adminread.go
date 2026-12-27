// axis: identity.api.admin-read | root: DirectoryReader

package api

import (
	"context"
	"strings"
)

// NameProjection is the directory name shape a cross-package consumer projects
// onto its own rows: the account handle, the display name and the account
// address (username / email). The full values are the background projection;
// Masked produces the user-facing redacted form.
// seam: identity/admin-read / 跨包目录名窄读投影（DirectoryReader.DisplayNames 返回），不出 wire
type NameProjection struct {
	UserName    string
	DisplayName string
	Account     string
}

// Masked returns the user-facing projection: each non-empty visible name keeps
// its first character and is otherwise redacted. The rule belongs to identity,
// so a consumer never re-derives the redaction locally.
func (p NameProjection) Masked() NameProjection {
	return NameProjection{
		UserName:    maskName(p.UserName),
		DisplayName: maskName(p.DisplayName),
		Account:     maskName(p.Account),
	}
}

func maskName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return string([]rune(value)[0]) + "**"
}

// DirectoryReader is the read-only directory port other capabilities consume
// over injected identity Module methods. It never returns a store handle or a
// shared account row.
type DirectoryReader interface {
	// BatchByIDs resolves accounts by id, preserving the order of the ids
	// given; unknown ids are omitted from the result.
	BatchByIDs(ctx context.Context, ids []string) ([]AdminUserSummary, error)
	// SearchIDs returns account ids whose username / email / phone / display
	// name matches the query, bounded by limit. An empty query returns nothing.
	SearchIDs(ctx context.Context, query string, limit int) ([]string, error)
	// DisplayNames projects the directory name shape for the given ids. Missing
	// accounts are omitted from the map.
	DisplayNames(ctx context.Context, ids []string) (map[string]NameProjection, error)
}
