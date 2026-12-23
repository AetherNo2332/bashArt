package assembly

import (
	"net/http"
	"time"

	"bashart/backend/capability/feedback"
	feedbackapi "bashart/backend/capability/feedback/api"
	feedbackstore "bashart/backend/capability/feedback/store"
	feedbacksurface "bashart/backend/capability/feedback/surface/http"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// Compile-time contract bindings between capability/feedback and the
// composition root's adapters.
var (
	_ feedbackapi.FeedbackSubmitter      = (*feedback.Module)(nil)
	_ feedbackapi.FeedbackReader         = (*feedback.Module)(nil)
	_ feedbackapi.FeedbackAdmin          = (*feedback.Module)(nil)
	_ feedbackapi.ResourceReferenceCheck = (*feedback.Module)(nil)
)

// wireFeedback builds the feedback store, module and HTTP surface. The
// capability owns user_feedback and stores attachment resource ids only; the
// delete-arbitration projection is attached to the assets reference checker by
// BuildSlice1 so a stored attachment keeps its bytes alive.
func wireFeedback(
	handle *sqldb.DB,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
) (*feedback.Module, http.Handler, error) {
	store, err := feedbackstore.New(feedbackstore.Deps{DB: handle})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback.store", "feedback store wiring failed", err)
	}
	module, err := feedback.New(feedback.Deps{
		Feedbacks: store,
		Now:       now,
		NewID:     newID,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback", "feedback module wiring failed", err)
	}
	handler, err := feedbacksurface.New(feedbacksurface.Deps{
		Submitter: module,
		Reader:    module,
		Admin:     module,
		UserID:    sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(auth)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback.surface", "feedback http wiring failed", err)
	}
	return module, handler, nil
}
