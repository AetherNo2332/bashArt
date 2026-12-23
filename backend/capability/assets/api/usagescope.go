// axis: assets.api.usage-scope | root: UserScopeUsage

package api

import (
	"context"
)

// UserScopeUsage supplies bytes that must be kept out of the account quota net
// caliber: ready resources bound to the caller's own (user-scope) OSS location.
// The resources and storage_locations tables are owned by assets; this narrow
// port keeps the injected storagequota capability from reading another domain's
// tables directly (R6). Q3c wires it to storagequota's UsageExclusion.
type UserScopeUsage interface {
	UserScopeBoundBytes(ctx context.Context, userID string) (int64, error)
}
