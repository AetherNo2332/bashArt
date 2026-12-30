package assembly

import (
	"context"
	"errors"
	"net/http"
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/feedback"
	feedbackapi "bashart/backend/capability/feedback/api"
	feedbackstore "bashart/backend/capability/feedback/store"
	feedbacksurface "bashart/backend/capability/feedback/surface/http"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// feedbackSubjects projects identity's Profile onto the feedback subject
// snapshot. The feedback capability never imports identity; this thin adapter
// copies only the submitter's user name and email facts.
type feedbackSubjects struct {
	identity *identity.Module
}

func (s feedbackSubjects) Subject(ctx context.Context, userID string) (feedbackapi.SubjectSnapshot, error) {
	if s.identity == nil {
		return feedbackapi.SubjectSnapshot{UserID: userID}, nil
	}
	profile, err := s.identity.Profile(ctx, userID)
	if err != nil {
		return feedbackapi.SubjectSnapshot{}, err
	}
	return feedbackapi.SubjectSnapshot{
		UserID:    profile.UserID,
		UserName:  profile.Username,
		UserEmail: profile.Email,
	}, nil
}

// feedbackAttachments adapts the assets resource read onto the feedback
// AttachmentLookup port. The closure resolves the live assets module at call
// time: feedback is wired before assets, so there is no construction cycle.
// assets.Module.Resource already enforces existence and ownership; a missing
// or foreign resource surfaces as an absent entry so the capability never
// confirms that another account's resource exists.
type feedbackAttachments struct {
	assets func() *assets.Module
}

func (a feedbackAttachments) ByIDs(ctx context.Context, userID string, ids []string) (map[string]feedbackapi.AttachmentMeta, error) {
	module := a.assets()
	if module == nil {
		return nil, errclassInternal("assembly.feedback.attachments", "assets attachment lookup is not wired")
	}
	metas := make(map[string]feedbackapi.AttachmentMeta, len(ids))
	for _, id := range ids {
		resource, err := module.Resource(ctx, userID, id)
		if err != nil {
			if errors.Is(err, assetsapi.ErrNotFound) {
				continue
			}
			return nil, err
		}
		metas[id] = feedbackapi.AttachmentMeta{
			ResourceID: resource.ID,
			Kind:       resource.Kind,
			SizeBytes:  resource.StoredBytes,
		}
	}
	return metas, nil
}

// Compile-time contract bindings between capability/feedback and the
// composition root's adapters.
var (
	_ feedbackapi.FeedbackSubmitter      = (*feedback.Module)(nil)
	_ feedbackapi.FeedbackReader         = (*feedback.Module)(nil)
	_ feedbackapi.FeedbackAdmin          = (*feedback.Module)(nil)
	_ feedbackapi.ResourceReferenceCheck = (*feedback.Module)(nil)
	_ feedbackapi.AttachmentLookup       = feedbackAttachments{}
)

// wireFeedback builds the feedback store, module and HTTP surface. The
// capability owns user_feedback and stores attachment resource ids only; the
// delete-arbitration projection is attached to the assets reference checker by
// BuildSlice1 so a stored attachment keeps its bytes alive. attachments
// resolves the live assets module through a late-bound closure to avoid the
// wiring cycle (feedback is wired before assets).
func wireFeedback(
	handle *sqldb.DB,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
	attachments func() *assets.Module,
) (*feedback.Module, http.Handler, error) {
	store, err := feedbackstore.New(feedbackstore.Deps{DB: handle})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback.store", "feedback store wiring failed", err)
	}
	module, err := feedback.New(feedback.Deps{
		Feedbacks:   store,
		Subjects:    feedbackSubjects{identity: auth},
		Attachments: feedbackAttachments{assets: attachments},
		Now:         now,
		NewID:       newID,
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
