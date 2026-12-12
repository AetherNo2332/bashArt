package bootstrap

import (
	"encoding/json"
	"sync"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// Legacy test injection stays in the test package; production admission belongs
// to TaskApplication and its installed transaction adapter.
var _ shortplayadapter.AdmissionHost = (*Host)(nil)

// Hooks belong to test fixtures and never occupy production Host state.
var shortplayFixtureHooks sync.Map

func (s *Host) SetShortplayTaskHook(hook func(string, CreateTaskRequest) (*model.Task, error)) {
	if hook == nil {
		shortplayFixtureHooks.Delete(s)
	} else {
		shortplayFixtureHooks.Store(s, hook)
	}
}

func (s *Host) CreateTaskWithCommit(user string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if s == nil || s.repo == nil || effect == nil {
		return nil, taskapp.ErrUnavailable
	}
	var req CreateTaskRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if err := restoreShortplayTaskInput(raw, req.Input); err != nil {
		return nil, err
	}
	applied := false
	req.afterTaskCreate = func(tx *repository.Repository, row *model.Task) error {
		if tx == nil || row == nil {
			return taskapp.ErrUnavailable
		}
		if err := effect(tx, row); err != nil {
			return err
		}
		applied = true
		return nil
	}
	value, _ := shortplayFixtureHooks.Load(s)
	hook, _ := value.(func(string, CreateTaskRequest) (*model.Task, error))
	if hook != nil {
		row, err := hook(user, req)
		if err != nil {
			return nil, err
		}
		// Existing injected hooks may commit the effect themselves. Hooks that
		// only seed a task still bind through a real repository transaction.
		if !applied && row != nil {
			if err := s.repo.Transaction(func(tx *repository.Repository) error {
				return req.afterTaskCreate(tx, row)
			}); err != nil {
				return nil, err
			}
		}
		if !applied || row == nil {
			return nil, taskapp.ErrUnavailable
		}
		return row, nil
	}
	if s.TaskApplication == nil || s.TaskHookAdapter == nil {
		return nil, taskapp.ErrUnavailable
	}
	var intent taskapp.TaskIntent
	if err := json.Unmarshal(raw, &intent); err != nil {
		return nil, err
	}
	afterCreate := s.TaskHookAdapter(req.afterTaskCreate)
	if afterCreate == nil {
		return nil, taskapp.ErrUnavailable
	}
	row, err := s.TaskApplication.CreateTask(user, intent, taskapp.SubmissionAuthority{AfterTaskCreate: afterCreate})
	if err != nil {
		return nil, err
	}
	if !applied || row == nil {
		return nil, taskapp.ErrUnavailable
	}
	return row, nil
}
