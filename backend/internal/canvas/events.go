package canvas

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// CanvasEventPage exposes the command read projection through the canvas facade.
type CanvasEventPage = commands.CanvasEventPage

type EventPageReader interface {
	ReadCanvasEventPage(context.Context, identity.Principal, string, commands.CanvasEventQuery) (commands.CanvasEventPage, error)
}

type EventReader struct {
	reader EventPageReader
}

func NewEventReader(reader EventPageReader) *EventReader {
	return &EventReader{reader: reader}
}

// CanvasEventPage mints a read-only account principal before entering the
// command service's transactional target authorization.
func (r *EventReader) CanvasEventPage(ctx context.Context, actor *model.User, canvasID string, after int64, epoch string, limit int) (CanvasEventPage, error) {
	facts, err := modelaccess.AccountFacts(actor, identity.NewCapabilitySet(identity.CapabilityRead))
	if err != nil {
		return CanvasEventPage{}, kernel.Forbidden("没有画布权限")
	}
	principal, err := authz.NewFactory().User(facts)
	if err != nil {
		return CanvasEventPage{}, kernel.Forbidden("没有画布权限")
	}
	if r == nil || r.reader == nil {
		return CanvasEventPage{}, kernel.Forbidden("画布事件读面未配置")
	}
	page, err := r.reader.ReadCanvasEventPage(ctx, principal, canvasID, commands.CanvasEventQuery{
		After: after, Epoch: strings.TrimSpace(epoch), Limit: limit,
	})
	return page, canvasEventPageError(err)
}

func canvasEventPageError(err error) error {
	var commandErr *commands.Error
	if !errors.As(err, &commandErr) {
		if errors.Is(err, canvasadapter.ErrTargetForbidden) || errors.Is(err, canvasadapter.ErrAccountInactive) ||
			errors.Is(err, canvasadapter.ErrPrincipalRequired) || errors.Is(err, canvasadapter.ErrCapabilityMissing) {
			return kernel.Forbidden("没有画布权限")
		}
		return err
	}
	status := http.StatusBadRequest
	switch commandErr.Reason {
	case "permission_denied":
		status = http.StatusForbidden
	case "entity_deleted":
		status = http.StatusNotFound
	}
	return &kernel.AppError{Status: status, Code: status, Reason: kernel.ErrorReason(commandErr.Reason), Message: commandErr.Message}
}
