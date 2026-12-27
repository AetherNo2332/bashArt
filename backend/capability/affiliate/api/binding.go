// axis: affiliate.api.binding | root: Binder

package api

import (
	"context"
)

// BindRequest binds one referred user to an affiliate code.
// seam: affiliate/binding / Binder 端口入参，HTTP 写体由 handler 本地 bindRequest 承载，不出 wire
type BindRequest struct {
	Code           string
	ReferredUserID string
}

// Binder owns the binding invariant: one user binds to at most one promoter,
// repeating the same bind is idempotent, self-bind and conflicting rebinds are
// refused.
type Binder interface {
	Bind(ctx context.Context, req BindRequest) (string, error)
}
