package assembly

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/identity"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/modules/canvas"
	canvasapi "bashart/backend/modules/canvas/api"
	"bashart/backend/modules/critique"
	critiqueapi "bashart/backend/modules/critique/api"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
)

// platformWorkbenchDeliverySink is the Workbench consumer's terminal-result
// acknowledgement. Workbench reads its terminal state directly from Task
// snapshots; it has no second result row to update, so an explicit ack is the
// complete consumer action. The outbox still owns retry state.
type platformWorkbenchDeliverySink struct{}

func (platformWorkbenchDeliverySink) Deliver(context.Context, string, taskapi.Completion) error {
	return nil
}

// platformCritiqueDeliverySink wakes the Critique state machine with the
// durable terminal result. SyncReview is idempotent; a repeated delivery does
// not create a second report or duplicate a paid step.
type platformCritiqueDeliverySink struct {
	identity *identity.Module
	critique *critique.Module
}

func (s *platformCritiqueDeliverySink) Deliver(ctx context.Context, taskID string, completion taskapi.Completion) error {
	if s == nil || s.critique == nil || s.identity == nil {
		return errors.New("critique delivery sink is not wired")
	}
	owner, jobID := strings.TrimSpace(completion.OwnerUserID), strings.TrimSpace(completion.BusinessRef)
	if owner == "" || jobID == "" {
		return fmt.Errorf("critique task %q completion lacks trusted owner or review job reference", taskID)
	}
	if _, err := platformIdentitySubject(ctx, s.identity, owner); err != nil {
		return fmt.Errorf("critique delivery owner: %w", err)
	}
	if _, err := s.critique.SyncReview(ctx, critiqueapi.Caller{UserID: owner}, jobID); err != nil {
		// Invalid model output is a durable, already-recorded review outcome;
		// retrying the delivery cannot change it. Infrastructure errors still
		// fail the sink so Task's outbox retries them with backoff.
		if errors.Is(err, critiqueapi.ErrInvalidOutput) || errors.Is(err, critiqueapi.ErrStale) ||
			errors.Is(err, critiqueapi.ErrSourceMissing) || errors.Is(err, critiqueapi.ErrDenied) {
			return nil
		}
		return err
	}
	return nil
}

// platformCanvasDeliverySink writes a terminal generation result back onto the
// canvas node named by the trusted BusinessRef. It is a pure value mapping:
// taskapi.Completion → canvasapi.TaskResult, then the canvas Writeback façade
// folds it into one Surface=program command (outputs append, currentOutputId
// CAS, status/error/lastTaskId). Permanent refusals (canvas or node deleted,
// undecodable ref) are already final, so they are acknowledged; everything
// else stays retryable in the Task outbox.
type platformCanvasDeliverySink struct {
	identity *identity.Module
	canvas   *canvas.Module
}

func (s *platformCanvasDeliverySink) Deliver(ctx context.Context, taskID string, completion taskapi.Completion) error {
	if s == nil || s.canvas == nil || s.identity == nil {
		return errors.New("canvas delivery sink is not wired")
	}
	owner := strings.TrimSpace(completion.OwnerUserID)
	if owner == "" {
		return fmt.Errorf("canvas task %q completion lacks a trusted owner", taskID)
	}
	principal, err := platformIdentitySubject(ctx, s.identity, owner)
	if err != nil {
		return fmt.Errorf("canvas delivery owner: %w", err)
	}
	resources := make([]canvasapi.TaskResource, 0, len(completion.Resources))
	for _, resource := range completion.Resources {
		resources = append(resources, canvasapi.TaskResource{
			ID: resource.ID, Kind: resource.Kind, Role: resource.Role, Name: resource.Name,
		})
	}
	result := canvasapi.TaskResult{
		TaskID:      taskID,
		BusinessRef: completion.BusinessRef,
		Status:      completion.Status,
		Error:       completion.Error,
		At:          time.Now().UTC().Format(time.RFC3339),
		Resources:   resources,
	}
	if _, err := s.canvas.ApplyResult(ctx, principal, result); err != nil {
		if errors.Is(err, canvasapi.ErrEntityDeleted) || errors.Is(err, canvasapi.ErrInvalidCommand) ||
			errors.Is(err, canvasapi.ErrUnauthorized) {
			return nil
		}
		return err
	}
	return nil
}

// platformDramaDeliverySink wakes the Drama reconciler for the work named by
// the terminal task's BusinessRef. ReconcileWork is idempotent and re-reads the
// Task/Billing snapshot before recording any cut, receipt or transition.
type platformDramaDeliverySink struct {
	identity *identity.Module
	drama    *drama.Module
}

func (s *platformDramaDeliverySink) Deliver(ctx context.Context, taskID string, completion taskapi.Completion) error {
	if s == nil || s.drama == nil || s.identity == nil {
		return errors.New("drama delivery sink is not wired")
	}
	owner, workID := strings.TrimSpace(completion.OwnerUserID), strings.TrimSpace(completion.BusinessRef)
	if owner == "" || workID == "" {
		return fmt.Errorf("drama task %q completion lacks trusted owner or work reference", taskID)
	}
	if _, err := platformIdentitySubject(ctx, s.identity, owner); err != nil {
		return fmt.Errorf("drama delivery owner: %w", err)
	}
	if _, err := s.drama.ReconcileWork(ctx, dramaapi.Caller{UserID: owner}, workID); err != nil {
		// Only a permanently classified refusal is already final. Deferred
		// settlement/readiness, concurrent conflicts and confirmation-gated
		// states stay retryable in the Task outbox instead of being silently
		// acknowledged as delivered.
		if errors.Is(err, dramaapi.ErrDenied) || errors.Is(err, dramaapi.ErrInvalid) {
			return nil
		}
		return err
	}
	return nil
}
