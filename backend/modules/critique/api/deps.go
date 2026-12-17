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
//
// Adapter requirements against the final A signatures (do not change this
// package for wiring; every extra task field is supplied by the adapter):
//
//   - SubmitStep → capability/task api.ControlPlane.SubmitForPrincipal with an
//     ordinary api.Submission. The domain supplies StepSubmission.JobID (use as
//     BusinessRef and/or Metadata), StepID (use as Target.ID; Target.Kind and
//     ConsumerKind are the adapter/main's registered business identifiers),
//     OwnerUserID (task api.Principal: OwnerKind "user", UserID, Actor), Kind,
//     Dimension, the stable IdempotencyKey (must be passed through unchanged so
//     a replayed step admission returns the same task), Fingerprint and
//     RubricVersion (metadata), Prompt, References, and MaxChargeMicrocredits
//     (Intent.MaxChargeMicrocredits). Capability, Model and Operation are fixed
//     by the adapter/main from the workload's generation capability profile:
//     critique never picks a provider or decides model capability. Reference
//     mapping: StepReference.InputID is the pinned AssetVersion.ID; assembly
//     resolves it to the ordinary task api.Reference{ResourceID, Kind, Role}.
//     Return StepHandle{TaskID: Handle.TaskID, OrderID: Handle.OrderID,
//     Status: normalized api.Task* state, Replayed: Handle.Replayed}.
//   - StepState → ControlPlane.Snapshot(principal, taskID); the mechanical
//     mapping of api.TaskSnapshot fields is documented on StepState.
//   - CancelStep → ControlPlane.CancelTask(principal, taskID, reason) with a
//     stable non-empty reason such as "critique_review_canceled"; the Handle/
//     error mapping is documented on StepCancelResult. A running task with a
//     live lease answers running+CancelRequested and is not terminal yet.
//     The adapter must not translate "running with cancel requested" into
//     Canceled=true; otherwise the review would stop reconciling the task.
//   - Principal: the assembly converts api.Caller to task api.Principal at the
//     contract boundary (OwnerKind "user"; UserID=caller.UserID; Actor=user).
//     A missing/denied principal is an error; the domain never fabricates one.
//   - Big-int accounting stays in task/billing: the adapter passes Usage
//     through task settlement and never lets critique read charged amounts.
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
	// RubricVersion is the active immutable rubric version. Empty means
	// DefaultRubricVersion. New reviews default to it, and a stored report or
	// in-flight job whose rubric version differs from it reads stale.
	RubricVersion string
}
