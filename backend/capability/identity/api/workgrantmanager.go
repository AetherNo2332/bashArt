// axis: identity.api.work-grant-manager | root: WorkerGrantManager

package api

import (
	"context"
)

// WorkerGrantManager issues and verifies the short-lived HMAC grants workers
// present when they claim runs and tasks.
type WorkerGrantManager interface {
	IssueRunLease(ctx context.Context, request GrantRequest) (Grant, error)
	VerifyRunLease(ctx context.Context, raw string, body []byte) (Claims, error)
	IssueTaskGrant(ctx context.Context, request GrantRequest) (Grant, error)
	VerifyTaskGrant(ctx context.Context, raw string, body []byte) (Claims, error)
}
