package app

import (
	"context"
	"encoding/json"
	"testing"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	diagnosticpersist "yingce/backend/internal/observability/persistence"
	"yingce/backend/internal/production"
	"yingce/backend/internal/redact"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskmod "yingce/backend/internal/task"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

var containsString = cloudAgentContainsString

type DiagnosticClientEvent = observability.DiagnosticClientEvent
type DiagnosticRuntime = observability.DiagnosticRuntime
type DiagnosticExportRequest = observability.DiagnosticExportRequest
type DiagnosticPreview = observability.DiagnosticPreview
type DiagnosticBundle = observability.DiagnosticBundle

var redactDiagnosticHeaders = redact.RedactDiagnosticHeaders

type diagnosticTestBrand struct{ service *Service }

func (b diagnosticTestBrand) DiagnosticBrand() (observability.DiagnosticBrand, error) {
	name, slug := b.service.DiagnosticBrandIdentity()
	return observability.DiagnosticBrand{Name: name, Slug: slug}, nil
}
func injectDiagnosticTestDomain(t *testing.T, svc *Service) *Service {
	t.Helper()
	injectStep15AppearanceTestRuntime(t, svc)
	domain, err := observability.NewDiagnosticService(observability.DiagnosticOptions{Store: diagnosticpersist.Store{Repository: svc.repo}, Brand: diagnosticTestBrand{svc}})
	if err != nil {
		t.Fatal(err)
	}
	svc.DiagnosticService = domain
	return svc
}

type shortplayTestRuntime struct {
	service *Service
	canvas  shortplay.CanvasCommitter
}

func (r shortplayTestRuntime) Canvas() shortplay.CanvasCommitter { return r.canvas }
func (r shortplayTestRuntime) ModelOptions(u, c string) ([]shortplay.ModelOption, error) {
	return r.service.ShortplayModelOptions(u, c)
}
func (r shortplayTestRuntime) RequireModel(u, c string, m shortplay.ModelChoice) error {
	return r.service.RequireShortplayModel(u, c, m)
}
func (r shortplayTestRuntime) ImageRequest(m shortplay.ModelChoice, a, b string) shortplay.ImageRequest {
	return r.service.ShortplayImageRequest(m, a, b)
}
func (r shortplayTestRuntime) WritingSkill(u string, ref *shortplay.SkillRef) (*production.WritingSkill, error) {
	return r.service.ShortplayWritingSkill(u, ref)
}
func (r shortplayTestRuntime) SubmitTaskForJob(job *model.ShortplayJob, u string, req shortplay.TaskRequest, payload string) (*model.Task, error) {
	return (shortplay.Submission{Tasks: r}).SubmitTaskForJob(job, u, req, payload)
}
func (r shortplayTestRuntime) Submit(userID, shortplayID string, req shortplay.TaskRequest, effect shortplay.TaskCreatedEffect) (*model.Task, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return (shortplayadapter.Admission{Host: r.service}).Submit(userID, shortplayID, raw, func(tx shortplayadapter.CreationTxPort, row *model.Task) error {
		return effect(tx, row)
	})
}
func (r shortplayTestRuntime) RunWorker(fn func(context.Context)) {
	r.service.WorkerRuntime().GoLoop(fn)
}
func (r shortplayTestRuntime) IsDraining() bool { return r.service.WorkerRuntime().IsDraining() }

func injectShortplayTestDomain(t *testing.T, svc *Service) {
	t.Helper()
	commands, err := cloudAgentCanvasCommandService(svc.repo)
	if err != nil {
		t.Fatal(err)
	}
	runtime := shortplayTestRuntime{service: svc, canvas: shortplaypersist.Canvas{Commands: commands, Repository: svc.repo}}
	domain, err := shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: svc.repo}, Runtime: runtime})
	if err != nil {
		t.Fatal(err)
	}
	svc.ShortplayService = domain
}

func wireShortplayTestControl(t *testing.T, svc *Service) {
	t.Helper()
	authorizer, err := shortplayadapter.NewAuthorizer(shortplayadapter.AuthorizerOptions{Repository: svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	targets := authz.NewRegistry()
	if err := targets.RegisterTarget(shortplayadapter.KindShortplay, authorizer); err != nil {
		t.Fatal(err)
	}
	control, err := taskmod.NewControlService(taskmod.ControlOptions{Repository: svc.repo, Targets: targets})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTaskControl(control)
}

func shortplaySubmissionBinding(t *testing.T, svc *Service, job *model.ShortplayJob, userID string) (repository.TaskCreateHook, error) {
	t.Helper()
	effect, err := (shortplayadapter.Admission{Host: svc}).PrepareBinding(userID, job.ShortplayID)
	if err != nil {
		return nil, err
	}
	return func(tx *repository.Repository, task *model.Task) error { return effect(tx, task) }, nil
}
