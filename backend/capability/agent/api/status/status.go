// Package status contains the string values of the agent DTO status fields.
// It is a constants-only package so the api facade stays inside its export budget.
package status

// Session statuses.
const (
	SessionActive   = "active"
	SessionArchived = "archived"
)

// Run statuses.
const (
	RunQueued          = "queued"
	RunRunning         = "running"
	RunWaitingApproval = "waiting_approval"
	RunSucceeded       = "succeeded"
	RunFailed          = "failed"
	RunCanceled        = "canceled"
)

// Message / queue statuses.
const (
	MessageQueued    = "queued"
	MessageClaimed   = "claimed"
	MessageCompleted = "completed"
	MessageWithdrawn = "withdrawn"
)

// Approval statuses.
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
)
