package assembly

import (
	"context"
	"errors"
	"fmt"
	"strings"

	taskapi "bashart/backend/capability/task/api"
	critiqueapi "bashart/backend/modules/critique/api"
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
type critiqueDeliveryPort interface {
	SyncReview(ctx context.Context, caller critiqueapi.Caller, jobID string) (critiqueapi.ReviewView, error)
}

type platformCritiqueDeliverySink struct {
	identity identitySubjectReader
	critique critiqueDeliveryPort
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
		// Every refusal is surfaced to the Task outbox: the delivery row records
		// the failure and retries with backoff, reaching the durable "failed"
		// state instead of being silently acknowledged as delivered.
		return fmt.Errorf("critique delivery task %s: %w", taskID, err)
	}
	return nil
}

// platformDramaDeliverySink wakes the Drama reconciler for the work named by
// the terminal task's BusinessRef. ReconcileWork is idempotent and re-reads the
// Task/Billing snapshot before recording any cut, receipt or transition.
type dramaDeliveryPort interface {
	ReconcileWork(ctx context.Context, caller dramaapi.Caller, workID string) ([]dramaapi.JobResultOutcome, error)
}

type platformDramaDeliverySink struct {
	identity identitySubjectReader
	drama    dramaDeliveryPort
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
		// Like Critique, every refusal is returned to the Task outbox so the
		// delivery row records the failure and retries with backoff. Nothing is
		// silently acknowledged as delivered.
		return fmt.Errorf("drama delivery task %s: %w", taskID, err)
	}
	return nil
}
