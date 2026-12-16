package api

import (
	"context"
	"time"
)

// Actions of the single authorization axis.
const (
	ActionRead  = "read"
	ActionWrite = "write"
)

// Authorizer is the single permission axis of modules/critique. The assembly
// adapter maps it onto capability/identity TargetAuthorizer; critique never
// parses roles, trusts request metadata or invents its own ownership rule.
type Authorizer interface {
	Authorize(ctx context.Context, caller Caller, action string, target AuthTarget) error
}

// ReviewStore is the persistence port of review jobs, their steps and their
// checkpoints. Every read is owner-scoped by the caller; cross-account reads
// report ErrNotFound. Every write is a revisioned compare-and-swap.
type ReviewStore interface {
	CreateJob(ctx context.Context, job ReviewJob) (ReviewJob, bool, error)
	GetJob(ctx context.Context, caller Caller, jobID string) (ReviewJob, error)
	JobByRequestKey(ctx context.Context, ownerUserID, requestKey string) (ReviewJob, bool, error)
	JobByReportID(ctx context.Context, caller Caller, reportID string) (ReviewJob, bool, error)
	ListJobs(ctx context.Context, caller Caller, source SourceRef) ([]ReviewJob, error)
	UpdateJob(ctx context.Context, job ReviewJob, expectedRevision int64) (ReviewJob, error)
	InsertSteps(ctx context.Context, steps []ReviewStep) error
	ListSteps(ctx context.Context, caller Caller, jobID string) ([]ReviewStep, error)
	UpdateStep(ctx context.Context, step ReviewStep, expectedRevision int64) (ReviewStep, error)
}

// Store is the complete persistence contract of modules/critique. The S4
// CritiqueStore contract is embedded unchanged and stays the only report /
// rubric persistence contract.
type Store interface {
	CritiqueStore
	ReviewStore
}

// StepTasks is the narrow seam onto ordinary Task/Generation execution. The
// assembly adapter submits a normal task for one review step and reads the
// normal task snapshot; critique runs no task queue of its own, selects no
// provider, computes no price and never settles or refunds a charge.
type StepTasks interface {
	SubmitStep(ctx context.Context, caller Caller, submission StepSubmission) (StepHandle, error)
	StepState(ctx context.Context, caller Caller, taskID string) (StepState, error)
	CancelStep(ctx context.Context, caller Caller, taskID string) (StepCancelResult, error)
}

// Deps is the complete dependency statement of modules/critique.
type Deps struct {
	Store      Store
	Source     CanvasReviewSource
	Authorizer Authorizer
	Steps      StepTasks
	Now        func() time.Time
	NewID      func() (string, error)
}
