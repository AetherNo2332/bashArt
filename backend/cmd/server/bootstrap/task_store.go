package bootstrap

import (
	"encoding/json"
	"errors"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
)

// taskStore is the task runtime's TaskStore. Pure persistence is delegated to
// taskstore; completion stays here because it needs the composition-scoped
// resource and project writers. The embedded interface and function field keep
// repository types out of this declaration.
type taskStore struct {
	taskapp.TaskStore
	save func(*model.Task, model.TaskStatus, []model.Result, func(taskapp.CompletionTxPort) error) error
}

var _ taskapp.TaskStore = taskStore{}

// newTaskStore wraps store with the scoped completion path. A store that does
// not implement taskstore.CompletionWriter keeps completion closed instead of
// falling back to a root repository. It is a function value so this adapter
// does not add another persistence-typed declaration to the bootstrap package.
var newTaskStore = func(store taskapp.TaskStore, svc *Host, media func() *taskapp.MediaRuntime) taskStore {
	writer, ok := store.(taskstore.CompletionWriter)
	if !ok {
		return taskStore{TaskStore: store}
	}
	return taskStore{TaskStore: store, save: func(t *model.Task, expected model.TaskStatus, results []model.Result, register func(taskapp.CompletionTxPort) error) error {
		if t == nil {
			return taskapp.ErrUnavailable
		}
		var hook func(*repository.Repository) error
		if register != nil {
			hook = func(tx *repository.Repository) error {
				if tx == nil || svc == nil {
					return taskapp.ErrUnavailable
				}
				if svc.ResourceWriterForStore == nil || svc.ProjectWriterForStore == nil {
					return errors.New("task transaction writers are not configured")
				}
				resources, err := svc.ResourceWriterForStore(tx)
				if err != nil {
					return err
				}
				if resources == nil {
					return errors.New("task resource transaction writer is unavailable")
				}
				projects, err := svc.ProjectWriterForStore(tx)
				if err != nil {
					return err
				}
				if projects == nil {
					return errors.New("task project transaction writer is unavailable")
				}
				// Visual-only completion needs scoped writers, but no media checkpoint owner.
				var mediaRuntime *taskapp.MediaRuntime
				if t.MediaRecoveryJSON != "" {
					if media == nil {
						return taskapp.ErrMediaUnavailable
					}
					mediaRuntime = media()
					if mediaRuntime == nil {
						return taskapp.ErrMediaUnavailable
					}
				}
				// Only checkpoint decoding uses the shared media owner; every
				// persistence access in registration is the supplied tx, including
				// project linking.
				return register(completionTx{
					finalize: func(value model.Task, raw json.RawMessage) (json.RawMessage, error) {
						v, e := projects.FinalizeProjectAssetImageTask(value, raw)
						return v.Result, e
					},
					recover: func(value model.Task) error {
						if tx == nil || svc == nil || projects == nil || mediaRuntime == nil {
							return taskapp.ErrUnavailable
						}
						if err := projects.RegisterTaskOutputFromTask(value); err != nil {
							return err
						}
						return registerRecoveredMedia(tx, svc, mediaRuntime, value)
					},
				})
			}
		}
		return writer.SaveTaskCompletion(t, expected, results, hook)
	}}
}

func (s taskStore) SaveCompletion(t *model.Task, expected model.TaskStatus, results []model.Result, register func(taskapp.CompletionTxPort) error) error {
	if s.save == nil {
		return taskapp.ErrUnavailable
	}
	return s.save(t, expected, results, register)
}

// completionTx binds project finalization and recovered-output registration to
// the caller's transaction through explicit closures. It retains no repository,
// so registration cannot fall back to the root handle.
type completionTx struct {
	finalize func(model.Task, json.RawMessage) (json.RawMessage, error)
	recover  func(model.Task) error
}

func (t completionTx) FinalizeProjectImage(value model.Task, raw json.RawMessage) (json.RawMessage, error) {
	if t.finalize == nil {
		return nil, taskapp.ErrUnavailable
	}
	return t.finalize(value, raw)
}

func (t completionTx) RegisterRecoveredOutputs(value model.Task) error {
	if t.recover == nil {
		return taskapp.ErrUnavailable
	}
	return t.recover(value)
}
