package bootstrap

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type step16MediaCompletionStore struct{ step16TimelineTaskStore }
type step16MediaCompletionTx struct {
	project *projectapp.Runtime
	repo    *repository.Repository
	svc     *Host
}

func (t step16MediaCompletionTx) FinalizeProjectImage(v model.Task, raw json.RawMessage) (json.RawMessage, error) {
	r, e := t.project.FinalizeProjectAssetImageTask(v, raw)
	return r.Result, e
}
func (t step16MediaCompletionTx) RegisterRecoveredOutputs(v model.Task) error {
	if e := t.project.RegisterTaskOutputFromTask(v); e != nil {
		return e
	}
	return step16RegisterFixtureMedia(t.repo, t.svc, v)
}
func (s step16MediaCompletionStore) SaveCompletion(t *model.Task, expected model.TaskStatus, results []model.Result, register func(taskapp.CompletionTxPort) error) error {
	var hook func(*repository.Repository) error
	if register != nil {
		hook = func(tx *repository.Repository) error {
			if tx == nil || s.svc.ResourceWriterForStore == nil || s.svc.ProjectWriterForStore == nil {
				return errors.New("task transaction writers unavailable")
			}
			resources, e := s.svc.ResourceWriterForStore(tx)
			if e != nil {
				return e
			}
			if resources == nil {
				return errors.New("task transaction resource writer unavailable")
			}
			projects, e := s.svc.ProjectWriterForStore(tx)
			if e != nil {
				return e
			}
			if projects == nil {
				return errors.New("task transaction project writer unavailable")
			}
			return register(step16MediaCompletionTx{projects, tx, s.svc})
		}
	}
	return s.Repository.SaveTaskCompletionWithRegistration(t, expected, results, hook)
}
func attachStep16MediaCompletionFixture(t *testing.T, s *Host) {
	t.Helper()
	s.ProjectWriterForStore = func(tx *repository.Repository) (*projectapp.Runtime, error) {
		if tx == nil {
			return nil, taskapp.ErrUnavailable
		}
		return projectapp.NewRuntime(projectTestStore{repo: tx}, projectTestHost{svc: s, repo: tx})
	}
	terminal, e := legacyFixtureNewStep16TaskTerminal(legacyFixtureStep16TaskTerminalOptions{Repository: s.repo, Service: s, Replay: func() *taskapp.ReplayService { return s.TextReplayApplication }, Media: func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }, Metadata: func(v model.Task) generation.ExecutionMetadata {
		return generation.ExecutionMetadata{Task: &v, UserID: v.UserID, TaskID: v.ID, TraceID: v.TraceID, RequestID: v.RequestID, BillingOrderID: v.BillingOrderID, Model: v.Model, Operation: v.Operation}
	}})
	if e != nil {
		t.Fatal(e)
	}
	owner, e := legacyFixtureNewStep16TaskCore(legacyFixtureStep16TaskCoreOptions{Service: s, Repository: s.repo, Store: step16MediaCompletionStore{step16TimelineTaskStore{Repository: s.repo, svc: s, media: func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }}}, Terminal: terminal, Media: func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }, Grants: step16TaskFixtureGrants{s}, Wake: s.WakeTaskDispatcher})
	if e != nil {
		t.Fatal(e)
	}
	s.TaskApplication = owner
	if err := legacyFixtureConfigureStep16TaskWorker(step16TaskFixtureWorkerOptions(s)); err != nil {
		t.Fatal(err)
	}
	if err := legacyFixtureConfigureStep16TaskCancellation(legacyFixtureStep16TaskCancellationOptions{Repository: s.repo, Service: s, Runtime: owner, Generation: func() *step16TaskFixtureGeneration { return &step16TaskFixtureGeneration{s} }}); err != nil {
		t.Fatal(err)
	}
}
