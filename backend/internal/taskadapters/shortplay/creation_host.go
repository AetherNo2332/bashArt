package shortplay

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// CreationTxBinder maps the task creation transaction to the shortplay commit
// port. It must return false for any other transaction; callers fail closed and
// never fall back to the root repository.
type CreationTxBinder func(taskapp.StoreTxPort) (CreationTxPort, bool)

// CreateTaskWithCommit submits the decoded shortplay task through the existing
// task authority and applies effect inside that same admission transaction.
// It is the shortplay consumer's only creation entry and adds no second task
// authority.
func CreateTaskWithCommit(runtime *taskapp.Runtime, bind CreationTxBinder, user string, raw json.RawMessage, effect TaskCreatedEffect) (*model.Task, error) {
	if runtime == nil || bind == nil || effect == nil {
		return nil, taskapp.ErrUnavailable
	}
	var intent taskapp.TaskIntent
	if err := logicalmodel.DecodeStateJSON(raw, &intent); err != nil {
		return nil, err
	}
	applied := false
	authority := taskapp.SubmissionAuthority{AfterTaskCreate: func(_ context.Context, port taskapp.StoreTxPort, task *model.Task) error {
		tx, ok := bind(port)
		if !ok || tx == nil {
			return taskapp.ErrUnavailable
		}
		if err := effect(tx, task); err != nil {
			return err
		}
		applied = true
		return nil
	}}
	created, err := runtime.CreateTask(user, intent, authority)
	if err != nil {
		return nil, err
	}
	if !applied || created == nil {
		return nil, taskapp.ErrUnavailable
	}
	return created, nil
}
