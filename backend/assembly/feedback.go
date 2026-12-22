package assembly

import (
	"context"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/audit"
	"bashart/backend/capability/feedback"
	feedbackapi "bashart/backend/capability/feedback/api"
	feedbackstore "bashart/backend/capability/feedback/store"
	feedbacksurface "bashart/backend/capability/feedback/surface/http"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

var (
	_ feedbackapi.UserFeedback  = (*feedback.Module)(nil)
	_ feedbackapi.AdminFeedback = (*feedback.Module)(nil)
)

type feedbackClock struct{ now func() time.Time }

func (c feedbackClock) Now() time.Time { return c.now() }

type feedbackIDGen struct{ newID func() (string, error) }

func (g feedbackIDGen) NewID() (string, error) { return g.newID() }

type feedbackAdminCheck struct{ auth *identity.Module }

func (c feedbackAdminCheck) IsAdmin(ctx context.Context, actor string) (bool, error) {
	if c.auth == nil || strings.TrimSpace(actor) == "" {
		return false, nil
	}
	profile, err := c.auth.Profile(ctx, actor)
	if err != nil {
		return false, err
	}
	return profile.Status == "active" && profile.Role == adminRole, nil
}

// wireFeedback builds the feedback store, module and HTTP surface.
// The store owns user_feedbacks; admin writes record governance audits same-tx.
func wireFeedback(
	handle *sqldb.DB,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
	auditModule *audit.Module,
) (*feedback.Module, http.Handler, error) {
	store, err := feedbackstore.New(feedbackstore.Deps{DB: handle})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback.store", "feedback store wiring failed", err)
	}
	module, err := feedback.New(feedbackapi.Deps{
		Store:      store,
		Audit:      auditModule,
		Clock:      feedbackClock{now: now},
		IDGen:      feedbackIDGen{newID: newID},
		AdminCheck: feedbackAdminCheck{auth: auth},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback", "feedback module wiring failed", err)
	}
	authorizeAdmin := adminActorAuthFirst(auth)
	handler, err := feedbacksurface.New(feedbacksurface.Deps{
		UserFeedback:  module,
		AdminFeedback: module,
		UserID:        sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return authorizeAdmin(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.feedback.surface", "feedback http wiring failed", err)
	}
	return module, handler, nil
}
