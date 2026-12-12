package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/skills"
)

type dramaIntegrationWorker struct {
	worker   *platform.Worker
	wake     chan struct{}
	dispatch func()
}

func (w *dramaIntegrationWorker) RunLoop(fn func(context.Context)) bool { return w.worker.GoLoop(fn) }
func (w *dramaIntegrationWorker) RunTask(fn func()) bool                { return w.worker.GoTask(fn) }
func (w *dramaIntegrationWorker) IsDraining() bool                      { return w.worker.IsDraining() }
func (w *dramaIntegrationWorker) WakeScheduler() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *dramaIntegrationWorker) SchedulerWake() <-chan struct{} { return w.wake }
func (w *dramaIntegrationWorker) WakeDispatcher()                { w.dispatch() }

type dramaIntegrationPlatform struct{ svc *Host }

func (p dramaIntegrationPlatform) SubmitPlatformTask(user string, job *model.DramaJob, req drama.TaskRequest) (*model.Task, bool, error) {
	business, key := drama.PlatformJobIdentity(req.ProjectID, nil, 0)
	if job != nil {
		settled, err := p.svc.repo.PlatformSettledSubmissionCount(user, "drama", job.ID+":")
		if err != nil {
			return nil, false, err
		}
		business, key = drama.PlatformJobIdentity(req.ProjectID, job, settled)
	}
	return p.svc.CreationGeneration.SubmitResolved(cpapp.ResolvedSubmission{UserID: user, Business: business, Key: key, DramaJob: job, Request: cpapp.TaskRequest{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, LogicalModelID: req.LogicalModelID, Model: req.Model, Input: req.Input}})
}

func attachDramaIntegrationRuntime(t *testing.T, svc *Host) *drama.Runtime {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("drama fixture requires repository")
	}
	if svc.DramaApplication != nil {
		return svc.DramaApplication
	}
	if svc.BillingApplication == nil {
		injectFinanceTestRuntime(t, svc)
	}
	if svc.AnalyticsApplication == nil {
		injectAdminAnalyticsTestRuntime(t, svc)
	}
	if svc.ResourceService == nil {
		injectResourceTestRuntime(t, svc)
	}
	if svc.ModelRuntime == nil {
		injectModelTestRuntime(t, svc)
	}
	if svc.ProjectRuntime == nil {
		attachProjectTestRuntime(t, svc)
	}
	worker := &dramaIntegrationWorker{worker: svc.Process.Worker(), wake: make(chan struct{}, 1), dispatch: svc.WakeTaskDispatcher}
	jobs, err := newDramaIntegrationJobs(dramaIntegrationOptions{
		Service: svc, Repository: svc.repo, Worker: worker, Coordinator: svc.PlatformCoordinator(),
		FFmpegBinary: renderFfmpegBinary, ProbeAudio: probeHasAudioStream, ResolveVoiceProfile: svc.ProjectRuntime.ResolveVoiceProfile,
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := drama.NewRuntime(drama.Dependencies{
		Store: &dramaIntegrationStore{repo: svc.repo}, Coordinator: svc.PlatformCoordinator(), Worker: worker,
		Models:        &dramaIntegrationModels{svc: svc, repo: svc.repo, skills: skills.New(svc.repo, svc.dataDir, nil)},
		DeleteProject: svc.ProjectRuntime.DeleteProject, Jobs: jobs.Ports(), PlatformTasks: dramaIntegrationPlatform{svc},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.DramaApplication = runtime
	return runtime
}

type dramaPlatformFixture struct {
	s          *Host
	runtime    *drama.Runtime
	project    *model.Project
	production *model.DramaProduction
	settings   drama.Settings
	submitting *model.DramaJob
}

func (r *dramaPlatformFixture) createTaskWith(job *model.DramaJob, choice drama.ModelChoice, capability, operation, prompt string, input map[string]any) (*model.Task, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return r.runtime.SubmitJobTask(r.project.UserID, r.project.ID, job, choice, capability, operation, prompt, raw)
}
