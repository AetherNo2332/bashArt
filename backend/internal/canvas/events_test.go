package canvas

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type eventPageReaderFunc func(context.Context, identity.Principal, string, commands.CanvasEventQuery) (commands.CanvasEventPage, error)

func (f eventPageReaderFunc) ReadCanvasEventPage(ctx context.Context, p identity.Principal, id string, q commands.CanvasEventQuery) (commands.CanvasEventPage, error) {
	return f(ctx, p, id, q)
}

func TestEventReaderMintsReadOnlyIdentityAndPreservesQuery(t *testing.T) {
	actor := &model.User{ID: "owner", Role: model.UserRoleUser, Status: model.UserStatusActive}
	ctx := context.Background()
	called := false
	reader := NewEventReader(eventPageReaderFunc(func(got context.Context, p identity.Principal, id string, q commands.CanvasEventQuery) (commands.CanvasEventPage, error) {
		called = true
		if got != ctx || p.Actor.ID != actor.ID || p.Subject() != "user:"+actor.ID || p.Owner.ID != actor.ID || p.OwnerID != actor.ID {
			t.Fatalf("unexpected identity or context: %+v", p)
		}
		if !p.HasCapability(identity.CapabilityRead) || p.HasCapability(identity.CapabilityWrite) {
			t.Fatalf("unexpected capabilities: %+v", p.Capabilities)
		}
		if id != "canvas" || q.After != 7 || q.Epoch != "epoch" || q.Limit != 20 {
			t.Fatalf("unexpected query: %s %+v", id, q)
		}
		return commands.CanvasEventPage{CanvasWatermark: commands.NewCanvasWatermark(id, "", 0, 9)}, nil
	}))
	page, err := reader.CanvasEventPage(ctx, actor, "canvas", 7, " epoch ", 20)
	if err != nil || page.EventSeq != 9 || !called {
		t.Fatalf("page = %+v, error = %v, called = %v", page, err, called)
	}
}

func TestEventReaderRejectsInvalidAccountsBeforeRead(t *testing.T) {
	reader := NewEventReader(eventPageReaderFunc(func(context.Context, identity.Principal, string, commands.CanvasEventQuery) (commands.CanvasEventPage, error) {
		t.Fatal("invalid account reached command reader")
		return commands.CanvasEventPage{}, nil
	}))
	for _, actor := range []*model.User{
		nil, {ID: "user", Role: model.UserRoleUser, Status: "disabled"},
		{ID: "user", Role: "unknown", Status: model.UserStatusActive},
	} {
		_, err := reader.CanvasEventPage(context.Background(), actor, "canvas", 0, "", 0)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("invalid account = %v", err)
		}
	}
}

func TestCanvasEventPageErrorPreservesStatusAndReason(t *testing.T) {
	for _, tc := range []struct {
		reason string
		status int
	}{
		{"invalid_argument", 400}, {"canvas_events_epoch_required", 400},
		{"permission_denied", 403}, {"entity_deleted", 404},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			source := &commands.Error{Reason: tc.reason, Message: "event read failed"}
			err := canvasEventPageError(fmt.Errorf("wrapped: %w", source))
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != tc.status || appErr.Code != tc.status ||
				string(appErr.Reason) != tc.reason || appErr.Message != source.Message {
				t.Fatalf("error = %#v", err)
			}
		})
	}
	source := errors.New("storage unavailable")
	if canvasEventPageError(source) != source || canvasEventPageError(nil) != nil {
		t.Fatal("non-command errors were changed")
	}
}
