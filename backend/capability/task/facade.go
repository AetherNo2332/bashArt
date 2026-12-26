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
	Quote                     = api.Quote
	TaskSnapshot              = api.TaskSnapshot
	TaskListQuery             = api.TaskListQuery
	TaskListItem              = api.TaskListItem
	TaskListPage              = api.TaskListPage
	RetryAuthorization        = api.RetryAuthorization
	Execution                 = api.Execution
	Billing                   = api.Billing
	Resource                  = api.Resource
	Action                    = api.Action
	ExecutionTask             = api.ExecutionTask
	Lease                     = api.Lease
	Claim                     = api.Claim
	Completion                = api.Completion
	Order                     = api.Order
	ControlPlane              = api.ControlPlane
	Prepared                  = api.Prepared
	Draft                     = api.Draft
	Grant                     = api.Grant
	ReserveSnapshot           = api.ReserveSnapshot
	ReserveRequest            = api.ReserveRequest
	Usage                     = api.Usage
	AdminTaskQuery            = api.AdminTaskQuery
	AdminUserTaskReader       = api.AdminUserTaskReader
	AdminTaskCounts           = api.AdminTaskCounts
	AdminQueueQuery           = api.AdminQueueQuery
	AdminOverviewReader       = api.AdminOverviewReader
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
	SalvageRequest            = api.SalvageRequest
	SalvageResult             = api.SalvageResult
)
