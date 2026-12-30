// Package feedback is the root of the feedback capability. The module joins the
// submission, triage and delete-arbitration projection subpackages; it owns no
// persistence, no HTTP and no business rule of its own.
package feedback

import (
	"context"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/capability/feedback/intake"
	"bashart/backend/capability/feedback/resourceref"
	"bashart/backend/capability/feedback/triage"
)

// Deps is the capability root's complete dependency statement.
type Deps struct {
	Feedbacks   api.FeedbackStore
	Subjects    api.SubjectReader
	Attachments api.AttachmentLookup
	Now         func() time.Time
	NewID       func() (string, error)
}

// Module is the composition root of the feedback capability.
type Module struct {
	intake *intake.T
	triage *triage.T
	refs   *resourceref.T
}

var (
	_ api.FeedbackSubmitter      = (*Module)(nil)
	_ api.FeedbackReader         = (*Module)(nil)
	_ api.FeedbackAdmin          = (*Module)(nil)
	_ api.ResourceReferenceCheck = (*Module)(nil)
)

// New validates the ports and wires the three invariant subpackages.
func New(deps Deps) (*Module, error) {
	intakeAxis, err := intake.New(intake.Deps{
		Store: deps.Feedbacks, Subjects: deps.Subjects, Attachments: deps.Attachments,
		Now: deps.Now, NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	triageAxis, err := triage.New(triage.Deps{
		Store: deps.Feedbacks, Now: deps.Now,
	})
	if err != nil {
		return nil, err
	}
	refs, err := resourceref.New(resourceref.Deps{Source: deps.Feedbacks})
	if err != nil {
		return nil, err
	}
	return &Module{intake: intakeAxis, triage: triageAxis, refs: refs}, nil
}

// ---------------------------------------------------------------------------
// User submission axis
// ---------------------------------------------------------------------------

// SubmitFeedback records one feedback item for the resolved caller.
func (m *Module) SubmitFeedback(ctx context.Context, userID string, in api.SubmitFeedbackInput) (api.Feedback, error) {
	return m.intake.Submit(ctx, userID, in)
}

// MyFeedbacks pages the resolved caller's own submissions.
func (m *Module) MyFeedbacks(ctx context.Context, userID string, query api.MyFeedbackQuery) (api.FeedbackPage, error) {
	return m.intake.Mine(ctx, userID, query)
}

// ---------------------------------------------------------------------------
// Administrator triage axis
// ---------------------------------------------------------------------------

// PageFeedbacks returns one administrator feedback page.
func (m *Module) PageFeedbacks(ctx context.Context, query api.AdminFeedbackQuery) (api.FeedbackPage, error) {
	return m.triage.Page(ctx, query)
}

// HandleFeedback records one triage decision on one submission.
func (m *Module) HandleFeedback(ctx context.Context, actor, id string, in api.HandleFeedbackInput) (api.Feedback, error) {
	return m.triage.Handle(ctx, actor, id, in)
}

// DeleteFeedback hard-deletes one submission.
func (m *Module) DeleteFeedback(ctx context.Context, actor, id string) error {
	return m.triage.Delete(ctx, actor, id)
}

// ---------------------------------------------------------------------------
// Delete-arbitration projection
// ---------------------------------------------------------------------------

// ResourceReferenced reports whether any feedback row still lists the resource
// as an attachment. It is a system-level existence check, not a caller read.
func (m *Module) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	return m.refs.ResourceReferenced(ctx, resourceID)
}
