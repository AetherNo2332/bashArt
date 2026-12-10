package runops

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type DirectorRun struct {
	UserID, RunID, CanvasID, Status string
	Revision                        int64
	Checkpoint                      json.RawMessage
}
type DirectorCommit struct {
	Transition DirectorTransition
	Call       *canvasruntime.Call
	ToolError  error
}
type DirectorTransaction interface {
	CurrentDirectorRun() (DirectorRun, error)
	DirectorPreview(canvasruntime.Call) (*canvasruntime.DirectorPreview, error)
	CommitDirector(DirectorCommit) error
}
type DirectorOperation interface {
	ReadDirectorRun(userID, runID string) (DirectorRun, error)
	DirectorResource(userID, resourceID string) PreviewResource
	WithDirectorTransaction(DirectorRun, func(DirectorTransaction) error) error
	DirectorConflict(error) bool
	DirectorBusinessError(error) bool
	WakeDirector()
}

func StartDirectorOperation(op DirectorOperation, run DirectorRun, call canvasruntime.Call, requestID string, timeout time.Duration) error {
	if missing(op) {
		return ErrUnavailable
	}
	return op.WithDirectorTransaction(run, func(tx DirectorTransaction) error {
		current, err := tx.CurrentDirectorRun()
		if err != nil {
			return err
		}
		preview, err := tx.DirectorPreview(call)
		if err != nil {
			if !op.DirectorBusinessError(err) {
				return err
			}
			return tx.CommitDirector(DirectorCommit{Call: &call, ToolError: err})
		}
		transition, err := StartDirector(current.Checkpoint, preview, requestID, time.Now(), timeout, call)
		if err != nil {
			return err
		}
		return tx.CommitDirector(DirectorCommit{Transition: transition})
	})
}
func AdvanceDirectorOperation(op DirectorOperation, run DirectorRun, call canvasruntime.Call) error {
	if missing(op) {
		return ErrUnavailable
	}
	transition, due, err := TimeoutDirector(run.Checkpoint, time.Now())
	if err != nil || !due {
		return err
	}
	return op.WithDirectorTransaction(run, func(tx DirectorTransaction) error {
		return tx.CommitDirector(DirectorCommit{Transition: transition, Call: &call})
	})
}
func SubmitDirectorOperation(op DirectorOperation, userID, runID, requestID, resourceID, message string) error {
	requestID, resourceID, message, err := ValidateDirectorSubmission(requestID, resourceID, message)
	if err != nil {
		return err
	}
	if missing(op) {
		return ErrUnavailable
	}
	defer op.WakeDirector()
	for attempt := 0; ; attempt++ {
		err = completeDirectorAttempt(op, userID, runID, requestID, resourceID, message)
		if !op.DirectorConflict(err) || attempt >= 2 {
			return err
		}
	}
}
func completeDirectorAttempt(op DirectorOperation, userID, runID, requestID, resourceID, message string) error {
	run, err := op.ReadDirectorRun(userID, runID)
	if err != nil {
		return DirectorNotFound()
	}
	resource := PreviewResource{}
	if resourceID != "" {
		resource = op.DirectorResource(userID, resourceID)
	}
	transition, call, err := CompleteDirector(run.Checkpoint, run.Status, requestID, resourceID, message, resource, time.Now())
	if err != nil {
		return err
	}
	return op.WithDirectorTransaction(run, func(tx DirectorTransaction) error {
		return tx.CommitDirector(DirectorCommit{Transition: transition, Call: &call, ToolError: transition.ToolError})
	})
}
