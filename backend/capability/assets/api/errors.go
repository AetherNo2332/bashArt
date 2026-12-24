// axis: none

package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels of the assets capability. Callers match with
// errors.Is; the transport maps them to a stable status and code through
// foundation/errclass, and no caller ever parses an error string. Every
// sentinel is built by errclass so errclass.Code and errclass.ClassOf classify
// a wrapped error instead of returning "".
var (
	// ErrInvalidInput rejects a malformed request (bad size, bad chunk index,
	// missing identity, unknown ingest mode).
	ErrInvalidInput = errclass.NewError(errclass.ClassInvalid, "assets.invalid_input", "invalid input")
	// ErrQuotaUnavailable marks the injected storagequota port as missing or
	// failing closed: assets never keeps a second quota rule, so a write cannot
	// be admitted without that port.
	ErrQuotaUnavailable = errclass.NewError(errclass.ClassUnavailable, "assets.quota_unavailable", "storage quota unavailable")
	// ErrReferenced classifies a resource that is still referenced. DeleteResources
	// no longer fails with it: it excludes the referenced resources (reported in
	// DeleteResult.Referenced) and deletes the rest of the batch. The sentinel
	// stays for callers that classify a shared resource.
	ErrReferenced = errclass.NewError(errclass.ClassConflict, "assets.referenced", "resource is referenced")
	// ErrNotFound covers a missing resource, asset, version or live session.
	ErrNotFound = errclass.NewError(errclass.ClassNotFound, "assets.not_found", "not found")
	// ErrStoreUnavailable wraps every persistence failure.
	ErrStoreUnavailable = errclass.NewError(errclass.ClassUnavailable, "assets.unavailable", "store unavailable")
	// ErrTooManySessions rejects a new chunk session past the per-user cap.
	ErrTooManySessions = errclass.NewError(errclass.ClassRateLimited, "assets.too_many_sessions", "too many active chunk sessions")
	// ErrDeletionPending classifies a trash/restore conflict: the resource is
	// still owned by a failed deletion outbox job and cannot be restored until
	// the retry completes (or is purged).
	ErrDeletionPending = errclass.NewError(errclass.ClassConflict, "assets.deletion_pending", "resource has a pending deletion retry")
	// ErrStorageConnectionFailed classifies a failed storage connection
	// self-check over the active object-storage port.
	ErrStorageConnectionFailed = errclass.NewError(errclass.ClassUnavailable, "assets.storage_unavailable", "storage connection test failed")
	// ErrLocationUnavailable classifies a resource whose bound location snapshot
	// is missing, inactive or cannot be resolved for the current operation.
	// The reader never silently falls back to another location or provider.
	ErrLocationUnavailable = errclass.NewError(errclass.ClassUnavailable, "assets.location_unavailable", "storage location unavailable")
	// ErrCredentialsUnavailable classifies a location whose stored credential
	// copy is missing or unreadable; the caller does not fall back to the
	// current provider's credentials.
	ErrCredentialsUnavailable = errclass.NewError(errclass.ClassUnavailable, "assets.credentials_unavailable", "storage credentials unavailable")
	// ErrLocationInUse classifies a deactivation refused because a resource
	// still references the snapshot. A referenced row can only be deactivated
	// after the binding moves; it is never deleted.
	ErrLocationInUse = errclass.NewError(errclass.ClassConflict, "assets.location_in_use", "storage location is in use")
	// ErrOffloadBudgetExceeded classifies a local-disk OSS-offload refusal: the
	// retained local copies or the free-space reserve leave no room for the
	// requested copy. This is the assets-local offload budget, not the account
	// storage quota ledger (owned by storagequota).
	ErrOffloadBudgetExceeded = errclass.NewError(errclass.ClassQuotaExceeded, "assets.offload_budget_exceeded", "local offload budget exceeded")
	// ErrUserOSSIncomplete classifies a user-owned OSS setting that is enabled but
	// missing required placement facts or credentials. The write fails closed:
	// it does not fall back to the platform placement.
	ErrUserOSSIncomplete = errclass.NewError(errclass.ClassInvalid, "assets.user_oss_incomplete", "user OSS configuration is incomplete")
	// ErrPlatformOSSIncomplete classifies an active platform snapshot that is
	// enabled but missing required placement facts or credentials. The write
	// fails closed instead of silently falling back to local.
	ErrPlatformOSSIncomplete = errclass.NewError(errclass.ClassUnavailable, "assets.platform_oss_incomplete", "platform OSS configuration is incomplete")
	// ErrRevisionConflict classifies a policy write whose expected revision does
	// not match the current row: a stale concurrent edit, not a value error.
	ErrRevisionConflict = errclass.NewError(errclass.ClassConflict, "assets.revision_conflict", "policy revision conflict")
	// ErrInvalidPolicy rejects an assets runtime policy document that fails
	// range validation before it is persisted.
	ErrInvalidPolicy = errclass.NewError(errclass.ClassInvalid, "assets.invalid_policy", "invalid assets policy")
	// ErrResourceNotReady classifies an admin preview/download against a resource
	// whose lifecycle status is not ready (still uploading or sealed/blocked).
	ErrResourceNotReady = errclass.NewError(errclass.ClassConflict, "assets.resource_not_ready", "resource is not ready")
)

// AdminMaxDeleteBatch caps one administrator delete batch. A larger batch is
// rejected fail-closed instead of silently truncated.
const AdminMaxDeleteBatch = 100
