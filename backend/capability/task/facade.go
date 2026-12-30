// Package task is the single task control plane. Its root is a thin aggregate:
// intake owns the submission order, execution owns fenced leases, view joins the
// snapshot and retry owns the fail-closed retry ceiling.
package task

import "bashart/backend/capability/task/api"

// Public aliases only; logic stays in the invariant subpackages.
type (
	Principal                 = api.Principal
	Target                    = api.Target
	Reference                 = api.Reference
	Intent                    = api.Intent
	Submission                = api.Submission
	Handle                    = api.Handle
	TaskQuote                 = api.TaskQuote
	TaskSnapshot              = api.TaskSnapshot
	TaskListQuery             = api.TaskListQuery
	TaskListItem              = api.TaskListItem
	TaskListPage              = api.TaskListPage
	RetryAuthorization        = api.RetryAuthorization
	Execution                 = api.Execution
	Billing                   = api.Billing
	TaskResource              = api.TaskResource
	Action                    = api.Action
	ExecutionTask             = api.ExecutionTask
	Lease                     = api.Lease
	Claim                     = api.Claim
	Completion                = api.Completion
	ControlPlane              = api.ControlPlane
	Prepared                  = api.Prepared
	Draft                     = api.Draft
	TaskControlGrant          = api.TaskControlGrant
	ReserveSnapshot           = api.ReserveSnapshot
	OrderReserveRequest       = api.OrderReserveRequest
	Usage                     = api.Usage
	AdminTaskQuery            = api.AdminTaskQuery
	AdminUserTaskReader       = api.AdminUserTaskReader
	AdminTaskCounts           = api.AdminTaskCounts
	AdminQueueQuery           = api.AdminQueueQuery
	TaskAdminOverviewReader   = api.TaskAdminOverviewReader
	TaskPolicy                = api.TaskPolicy
	MediaRecoveryRequest      = api.MediaRecoveryRequest
	MediaRecoveryResult       = api.MediaRecoveryResult
	MediaRecoveryBatchRequest = api.MediaRecoveryBatchRequest
	MediaRecoveryBatchResult  = api.MediaRecoveryBatchResult
	MediaRecoveryReceipt      = api.MediaRecoveryReceipt
	MediaRecoveryAdmin        = api.MediaRecoveryAdmin
	MediaRecoverByURLRequest  = api.MediaRecoverByURLRequest
	MediaRecoverURLResult     = api.MediaRecoverURLResult
	MediaQueryUpstreamRequest = api.MediaQueryUpstreamRequest
	MediaQueryUpstreamResult  = api.MediaQueryUpstreamResult
	TaskSalvageRequest        = api.TaskSalvageRequest
	SalvageResult             = api.SalvageResult
	TaskRescueResult          = api.TaskRescueResult
)
