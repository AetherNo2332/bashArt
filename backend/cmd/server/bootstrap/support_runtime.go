package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	diagnosticpersist "yingce/backend/internal/observability/persistence"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskmod "yingce/backend/internal/task"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// supportHost exposes only existing host abilities; it cannot reach the rest of Service.
type supportHost interface {
	ShortplayModelOptions(string, string) ([]shortplay.ModelOption, error)
	RequireShortplayModel(string, string, shortplay.ModelChoice) error
	ShortplayImageRequest(shortplay.ModelChoice, string, string) shortplay.ImageRequest
	ShortplayWritingSkill(string, *shortplay.SkillRef) (*production.WritingSkill, error)
	CreateTaskWithCommit(string, json.RawMessage, shortplayadapter.TaskCreatedEffect) (*model.Task, error)
	TaskPrincipal(string) (identity.Principal, error)
	GrantTaskTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
	DiagnosticBrandIdentity() (string, string)
}

type supportRuntime struct {
	Shortplay   *shortplay.Service
	Diagnostics *observability.DiagnosticService
	Applier     shortplayadapter.ResultApplier
}

func newSupportRuntime(repo *repository.Repository, cmds *commands.Service, worker *platform.Worker, host supportHost) (*supportRuntime, error) {
	if repo == nil || cmds == nil || worker == nil || nilSupportPort(host) {
		return nil, errors.New("support runtime: repository, canvas commands, worker and host are required")
	}
	runtime := shortplayRuntime{canvas: shortplaypersist.Canvas{Commands: cmds, Repository: repo}, host: host, worker: worker}
	plays, err := shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: repo}, Runtime: runtime})
	if err != nil {
		return nil, err
	}
	diagnostics, err := observability.NewDiagnosticService(observability.DiagnosticOptions{Store: diagnosticpersist.Store{Repository: repo}, Brand: diagnosticBrandReader{host: host}})
	if err != nil {
		return nil, err
	}
	return &supportRuntime{Shortplay: plays, Diagnostics: diagnostics, Applier: shortplayResultApplier{domain: plays}}, nil
}

func nilSupportPort(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	}
	return false
}

type shortplayRuntime struct {
	canvas shortplay.CanvasCommitter
	host   supportHost
	worker *platform.Worker
}

var _ shortplay.Runtime = shortplayRuntime{}
var _ shortplay.TaskSubmitter = shortplayRuntime{}

func (r shortplayRuntime) Canvas() shortplay.CanvasCommitter { return r.canvas }
func (r shortplayRuntime) ModelOptions(userID, capability string) ([]shortplay.ModelOption, error) {
	return r.host.ShortplayModelOptions(userID, capability)
}
func (r shortplayRuntime) RequireModel(userID, capability string, choice shortplay.ModelChoice) error {
	return r.host.RequireShortplayModel(userID, capability, choice)
}
func (r shortplayRuntime) ImageRequest(choice shortplay.ModelChoice, ratio, tier string) shortplay.ImageRequest {
	return r.host.ShortplayImageRequest(choice, ratio, tier)
}
func (r shortplayRuntime) WritingSkill(userID string, ref *shortplay.SkillRef) (*production.WritingSkill, error) {
	return r.host.ShortplayWritingSkill(userID, ref)
}
func (r shortplayRuntime) SubmitTaskForJob(job *model.ShortplayJob, userID string, req shortplay.TaskRequest, payload string) (*model.Task, error) {
	return (shortplay.Submission{Tasks: r}).SubmitTaskForJob(job, userID, req, payload)
}
func (r shortplayRuntime) RunWorker(fn func(context.Context)) {
	if r.worker != nil {
		r.worker.GoLoop(fn)
	}
}
func (r shortplayRuntime) IsDraining() bool { return r.worker == nil || r.worker.IsDraining() }

func (r shortplayRuntime) Submit(userID, shortplayID string, req shortplay.TaskRequest, effect shortplay.TaskCreatedEffect) (*model.Task, error) {
	if effect == nil {
		return nil, errors.New("shortplay: task creation effect is not configured")
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return (shortplayadapter.Admission{Host: r.host}).Submit(userID, shortplayID, raw, func(tx shortplayadapter.CreationTxPort, task *model.Task) error {
		return effect(tx, task)
	})
}

type shortplayResultApplier struct{ domain *shortplay.Service }

func (a shortplayResultApplier) ApplyTaskResult(ctx context.Context, lease taskmod.ExecutionLease) error {
	if a.domain == nil {
		return errors.New("shortplay applier: service repository is unavailable")
	}
	if ctx == nil || ctx.Err() != nil {
		return errors.New("shortplay applier: context is not active")
	}
	if lease.Target.Kind != shortplayadapter.KindShortplay || strings.TrimSpace(lease.Target.ID) == "" {
		return errors.New("shortplay applier: execution lease target is not a shortplay work")
	}
	return a.domain.ApplyTaskResult(ctx, lease.Target.ID, lease.Owner.ID, string(lease.TaskID))
}

type diagnosticBrandReader struct {
	host interface{ DiagnosticBrandIdentity() (string, string) }
}

func (r diagnosticBrandReader) DiagnosticBrand() (observability.DiagnosticBrand, error) {
	if nilSupportPort(r.host) {
		return observability.DiagnosticBrand{}, errors.New("diagnostics: brand host is unavailable")
	}
	name, slug := r.host.DiagnosticBrandIdentity()
	return observability.DiagnosticBrand{Name: name, Slug: slug}, nil
}
