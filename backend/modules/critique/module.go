// Package critique is the AI image critique domain: immutable rubric and
// report versions, the review state machine and the independent asset entry.
// It never imports canvas types and never writes to an original image.
package critique

import (
	"context"
	"fmt"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/review"
	"bashart/backend/modules/critique/rubric"
)

// Module is the critique aggregate. Its only state is the frozen review state
// machine and the injected persistence port.
type Module struct {
	reviews *review.T
	store   api.Store
}

// New is the only constructor of modules/critique.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Source == nil || deps.Authorizer == nil || deps.Steps == nil {
		return nil, fmt.Errorf("%w: critique Store, Source, Authorizer and Steps are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: critique Now and NewID are required", api.ErrInvalid)
	}
	svc, err := review.New(review.Deps{
		Store: deps.Store, Source: deps.Source, Authorizer: deps.Authorizer, Steps: deps.Steps,
		Now: deps.Now, NewID: deps.NewID, RubricVersion: deps.RubricVersion,
	})
	if err != nil {
		return nil, err
	}
	return &Module{reviews: svc, store: deps.Store}, nil
}

// EnsureDefaultRubric seeds the immutable default rubric version. Replaying it
// is idempotent; a different payload under the same version is a conflict.
func (m *Module) EnsureDefaultRubric(ctx context.Context) error {
	return m.store.PutRubric(ctx, rubric.Default())
}

// StartReview starts one review on the pinned asset snapshot.
func (m *Module) StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error) {
	return m.reviews.StartReview(ctx, caller, req)
}

// GetReview returns the persisted progress projection without IO.
func (m *Module) GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	return m.reviews.GetReview(ctx, caller, jobID)
}

// SyncReview reconciles tasks, detects staleness and advances the state machine.
func (m *Module) SyncReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	return m.reviews.SyncReview(ctx, caller, jobID)
}

// CancelReview cancels a review and its submitted task steps.
func (m *Module) CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	return m.reviews.CancelReview(ctx, caller, jobID)
}

// RetryReview retries the failed steps of a review, reusing succeeded steps.
func (m *Module) RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	return m.reviews.RetryReview(ctx, caller, jobID)
}

// Rereview starts a new review of the report's source at its current version.
func (m *Module) Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error) {
	return m.reviews.Rereview(ctx, caller, reportID, idempotencyKey)
}

// ListReviews returns the caller's review jobs for a source lineage.
func (m *Module) ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	return m.reviews.ListReviews(ctx, caller, source)
}

// GetReport returns one owner-scoped report with its staleness.
func (m *Module) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error) {
	return m.reviews.GetReport(ctx, caller, reportID)
}

// ListReports returns the owner-scoped report history of a source lineage.
func (m *Module) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error) {
	return m.reviews.ListReports(ctx, caller, source)
}

// Rubric returns one stored immutable rubric version payload.
func (m *Module) Rubric(ctx context.Context, version string) (api.RubricVersion, error) {
	rv, err := m.store.GetRubric(ctx, version)
	if err != nil {
		return api.RubricVersion{}, err
	}
	if _, err := rubric.ParseVersion(rv); err != nil {
		return api.RubricVersion{}, err
	}
	return rv, nil
}
