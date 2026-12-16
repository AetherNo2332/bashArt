package assembly

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/identity"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqltext"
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

// platformTaskOwnerAndRef reads only the task routing identity needed to invoke
// a domain's idempotent reconciler from a background delivery worker. Business
// state and all writes stay behind the domain module API.
func platformTaskOwnerAndRef(ctx context.Context, db *sql.DB, dialect, taskID string) (ownerUserID, businessRef string, err error) {
	if db == nil {
		return "", "", errors.New("task delivery database is not wired")
	}
	query := sqltext.Rebind(`SELECT user_id, business_ref FROM tasks WHERE id = ?`, dialect)
	err = db.QueryRowContext(ctx, query, strings.TrimSpace(taskID)).Scan(&ownerUserID, &businessRef)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", fmt.Errorf("task %q is missing for result delivery", taskID)
	}
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(ownerUserID), strings.TrimSpace(businessRef), nil
}

// platformCritiqueDeliverySink wakes the Critique state machine with the
// durable terminal result. SyncReview is idempotent; a repeated delivery does
// not create a second report or duplicate a paid step.
type platformCritiqueDeliverySink struct {
	db       *sql.DB
	dialect  string
	identity *identity.Module
	critique *critique.Module
}

func (s *platformCritiqueDeliverySink) Deliver(ctx context.Context, taskID string, _ taskapi.Completion) error {
	if s == nil || s.critique == nil || s.identity == nil {
		return errors.New("critique delivery sink is not wired")
	}
	owner, jobID, err := platformTaskOwnerAndRef(ctx, s.db, s.dialect, taskID)
	if err != nil {
		return err
	}
	if jobID == "" {
		return fmt.Errorf("critique task %q has no review job reference", taskID)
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

// platformDramaDeliverySink wakes the Drama reconciler for the work named by
// the terminal task's BusinessRef. ReconcileWork is idempotent and re-reads the
// Task/Billing snapshot before recording any cut, receipt or transition.
type platformDramaDeliverySink struct {
	db       *sql.DB
	dialect  string
	identity *identity.Module
	drama    *drama.Module
}

func (s *platformDramaDeliverySink) Deliver(ctx context.Context, taskID string, _ taskapi.Completion) error {
	if s == nil || s.drama == nil || s.identity == nil {
		return errors.New("drama delivery sink is not wired")
	}
	owner, workID, err := platformTaskOwnerAndRef(ctx, s.db, s.dialect, taskID)
	if err != nil {
		return err
	}
	if workID == "" {
		return fmt.Errorf("drama task %q has no work reference", taskID)
	}
	if _, err := platformIdentitySubject(ctx, s.identity, owner); err != nil {
		return fmt.Errorf("drama delivery owner: %w", err)
	}
	if _, err := s.drama.ReconcileWork(ctx, dramaapi.Caller{UserID: owner}, workID); err != nil {
		// The domain outcome is already durable for these classified terminal
		// outcomes; transport or storage failures still retry in the outbox.
		if errors.Is(err, dramaapi.ErrDeferred) || errors.Is(err, dramaapi.ErrDenied) ||
			errors.Is(err, dramaapi.ErrInvalid) || errors.Is(err, dramaapi.ErrConflict) ||
			errors.Is(err, dramaapi.ErrConfirmationRequired) || errors.Is(err, dramaapi.ErrConfirmationStale) {
			return nil
		}
		return err
	}
	return nil
}
