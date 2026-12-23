// Package feedback is the root of the user feedback capability. It joins the
// inbox invariant subpackage and owns no persistence, HTTP or domain rules of
// its own.
package feedback

import (
	"context"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/capability/feedback/inbox"
)

// Module is the composition root of the feedback capability.
type Module struct {
	inbox *inbox.T
}

var (
	_ api.UserFeedback  = (*Module)(nil)
	_ api.AdminFeedback = (*Module)(nil)
)

// New validates the ports and wires the inbox invariant subpackage.
func New(deps api.Deps) (*Module, error) {
	inb, err := inbox.New(inbox.Deps{
		Store:      deps.Store,
		Audit:      deps.Audit,
		Clock:      deps.Clock,
		IDGen:      deps.IDGen,
		AdminCheck: deps.AdminCheck,
	})
	if err != nil {
		return nil, err
	}
	return &Module{inbox: inb}, nil
}

// Submit creates a new feedback item owned by actor.
func (m *Module) Submit(ctx context.Context, actor string, req api.SubmitRequest) (api.Feedback, error) {
	return m.inbox.Submit(ctx, actor, req)
}

// ListMine returns one page of feedback items owned by userID.
func (m *Module) ListMine(ctx context.Context, userID string, query api.ListMineQuery) (api.FeedbackPage, error) {
	return m.inbox.ListMine(ctx, userID, query)
}

// AdminList returns one filtered page of all feedback items.
func (m *Module) AdminList(ctx context.Context, query api.AdminListQuery) (api.FeedbackPage, error) {
	return m.inbox.AdminList(ctx, query)
}

// AdminGet returns one feedback item by id.
func (m *Module) AdminGet(ctx context.Context, id string) (api.Feedback, error) {
	return m.inbox.AdminGet(ctx, id)
}

// AdminUpdate applies a partial status/reply update under optimistic CAS.
func (m *Module) AdminUpdate(ctx context.Context, actor, id string, req api.AdminUpdateRequest) (api.Feedback, error) {
	return m.inbox.AdminUpdate(ctx, actor, id, req)
}

// AdminArchive archives one feedback item under optimistic CAS.
func (m *Module) AdminArchive(ctx context.Context, actor, id string, expectedRevision int64) (api.Feedback, error) {
	return m.inbox.AdminArchive(ctx, actor, id, expectedRevision)
}

// AdminDelete removes one feedback item.
func (m *Module) AdminDelete(ctx context.Context, actor, id string) error {
	return m.inbox.AdminDelete(ctx, actor, id)
}
