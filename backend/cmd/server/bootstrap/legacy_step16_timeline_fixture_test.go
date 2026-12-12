package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
	timelineapp "yingce/backend/internal/timeline/application"
)

type legacyFixtureStep16TimelineStore struct{ repo *repository.Repository }
type legacyFixtureStep16TimelineError struct{ cause error }

func (e legacyFixtureStep16TimelineError) Error() string { return e.cause.Error() }
func (e legacyFixtureStep16TimelineError) Unwrap() error { return e.cause }
func (e legacyFixtureStep16TimelineError) Is(target error) bool {
	return target == timelineapp.ErrTaskStateConflict
}
func legacyFixtureStep16TimelineStoreError(err error) error {
	if errors.Is(err, repository.ErrTaskStateConflict) {
		return legacyFixtureStep16TimelineError{err}
	}
	return err
}
func (s legacyFixtureStep16TimelineStore) SaveCompletion(task *model.Task, expected model.TaskStatus) error {
	return legacyFixtureStep16TimelineStoreError(s.repo.SaveTaskCompletion(task, expected, nil))
}
func (s legacyFixtureStep16TimelineStore) UpdateTerminal(id, owner string, expected, status model.TaskStatus, stage, message string, at time.Time) (bool, error) {
	ok, err := s.repo.UpdateTaskTerminalState(id, owner, expected, status, stage, message, at)
	return ok, legacyFixtureStep16TimelineStoreError(err)
}
func (s legacyFixtureStep16TimelineStore) UpdateProgress(id, owner, stage string, value int) error {
	return legacyFixtureStep16TimelineStoreError(s.repo.UpdateTaskProgressForLease(id, owner, stage, value))
}
func legacyFixtureNewStep16TimelineRuntime(repo *repository.Repository, svc *Host, submit timelineapp.SubmissionPort) (*timelineapp.Service, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, timelineapp.ErrUnavailable
	}
	return timelineapp.New(legacyFixtureStep16TimelineStore{repo}, svc.ResourceService, submit, timelineapp.Effects{Draining: svc.Process.IsDraining,
		RequireTranscription: func() error { return svc.Platform().RequireFeature(platform.FeatureTimelineTranscription) },
		Policy:               func() error { _, err := svc.Platform().RuntimePolicy(); return err },
		Log:                  svc.ProjectLog})
}

type step16TimelineTestSubmission struct{ svc *Host }

func (p step16TimelineTestSubmission) SubmitLocalTask(ctx context.Context, user string, intent taskapp.TaskIntent, a taskapp.SubmissionAuthority) (*model.Task, error) {
	if p.svc == nil || p.svc.TaskApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	return p.svc.TaskApplication.SubmitLocalTask(ctx, user, intent, a)
}
func injectStep16TimelineTestRuntime(t *testing.T, s *Host) *Host {
	t.Helper()
	injectStep16TimelineTaskOwner(t, s)
	owner, err := legacyFixtureNewStep16TimelineRuntime(s.repo, s, step16TimelineTestSubmission{s})
	if err != nil {
		t.Fatal(err)
	}
	s.TimelineApplication = owner
	return s
}

func injectStep16TimelineTaskOwner(t *testing.T, s *Host) {
	t.Helper()
	if s.TaskApplication != nil {
		return
	}
	injectSettingsMigrationTestRuntime(t, s)
	attachProjectTestRuntime(t, s)
	injectModelTestRuntime(t, s)
	injectEcommerceAgentTestRuntime(t, s)
	injectEcommerceCreativeTestRuntime(t, s)
	injectAdminAnalyticsTestRuntime(t, s)
	attachTextReplayTestRuntime(t, s)
	terminal, err := legacyFixtureNewStep16TaskTerminal(legacyFixtureStep16TaskTerminalOptions{Repository: s.repo, Service: s, Replay: func() *taskapp.ReplayService { return s.TextReplayApplication }, Media: func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }, Metadata: func(v model.Task) generation.ExecutionMetadata {
		return generation.ExecutionMetadata{UserID: v.UserID, TaskID: v.ID, TraceID: v.TraceID, RequestID: v.RequestID, BillingOrderID: v.BillingOrderID, Model: v.Model, Operation: v.Operation}
	}})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := legacyFixtureNewStep16TaskCore(legacyFixtureStep16TaskCoreOptions{Service: s, Repository: s.repo, Media: func() *taskapp.MediaRuntime { return s.TaskMediaRuntime }, Terminal: terminal, Grants: step16TaskFixtureGrants{s}, Wake: s.Process.Wake})
	if err != nil {
		t.Fatal(err)
	}
	s.TaskApplication = owner
	s.TaskHookAdapter = step16TimelineTaskEffect
	s.CommitTransactionTask = step16CommitFixtureTransaction
	if err := legacyFixtureConfigureStep16TaskWorker(step16TaskFixtureWorkerOptions(s)); err != nil {
		t.Fatal(err)
	}
	if err := legacyFixtureConfigureStep16TaskCancellation(legacyFixtureStep16TaskCancellationOptions{Repository: s.repo, Service: s, Runtime: owner, Generation: func() *step16TaskFixtureGeneration { return &step16TaskFixtureGeneration{s} }}); err != nil {
		t.Fatal(err)
	}
}
