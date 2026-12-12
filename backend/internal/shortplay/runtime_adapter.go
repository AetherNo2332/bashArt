package shortplay

import (
	"context"
	"errors"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// Host is the host-owned execution surface the adapter forwards to. The
// composition root supplies the model catalog and writing skill owners; the
// adapter never imports task admission or persistence.
type Host interface {
	ShortplayModelOptions(string, string) ([]ModelOption, error)
	RequireShortplayModel(string, string, ModelChoice) error
	ShortplayImageRequest(ModelChoice, string, string) ImageRequest
	ShortplayWritingSkill(string, *SkillRef) (*production.WritingSkill, error)
}

// RuntimeOptions are the already-created owners of one shortplay runtime. The
// submission and worker hooks stay functions so the domain never imports the
// task admission or platform worker types.
type RuntimeOptions struct {
	Canvas   CanvasCommitter
	Host     Host
	Submit   func(userID, shortplayID string, req TaskRequest, effect TaskCreatedEffect) (*model.Task, error)
	RunLoop  func(func(context.Context))
	Draining func() bool
}

// RuntimeAdapter implements Runtime and TaskSubmitter over explicit owners.
type RuntimeAdapter struct {
	canvas   CanvasCommitter
	host     Host
	submit   func(userID, shortplayID string, req TaskRequest, effect TaskCreatedEffect) (*model.Task, error)
	runLoop  func(func(context.Context))
	draining func() bool
}

var _ Runtime = RuntimeAdapter{}
var _ TaskSubmitter = RuntimeAdapter{}

// NewRuntimeAdapter wires a shortplay runtime without retaining a Host
// aggregate or a persistence handle.
func NewRuntimeAdapter(options RuntimeOptions) RuntimeAdapter {
	return RuntimeAdapter{
		canvas:   options.Canvas,
		host:     options.Host,
		submit:   options.Submit,
		runLoop:  options.RunLoop,
		draining: options.Draining,
	}
}

func (r RuntimeAdapter) Canvas() CanvasCommitter { return r.canvas }
func (r RuntimeAdapter) ModelOptions(userID, capability string) ([]ModelOption, error) {
	return r.host.ShortplayModelOptions(userID, capability)
}
func (r RuntimeAdapter) RequireModel(userID, capability string, choice ModelChoice) error {
	return r.host.RequireShortplayModel(userID, capability, choice)
}
func (r RuntimeAdapter) ImageRequest(choice ModelChoice, ratio, tier string) ImageRequest {
	return r.host.ShortplayImageRequest(choice, ratio, tier)
}
func (r RuntimeAdapter) WritingSkill(userID string, ref *SkillRef) (*production.WritingSkill, error) {
	return r.host.ShortplayWritingSkill(userID, ref)
}
func (r RuntimeAdapter) SubmitTaskForJob(job *model.ShortplayJob, userID string, req TaskRequest, payload string) (*model.Task, error) {
	return (Submission{Tasks: r}).SubmitTaskForJob(job, userID, req, payload)
}
func (r RuntimeAdapter) RunWorker(fn func(context.Context)) {
	if r.runLoop != nil {
		r.runLoop(fn)
	}
}
func (r RuntimeAdapter) IsDraining() bool { return r.draining == nil || r.draining() }

func (r RuntimeAdapter) Submit(userID, shortplayID string, req TaskRequest, effect TaskCreatedEffect) (*model.Task, error) {
	if effect == nil {
		return nil, errors.New("shortplay: task creation effect is not configured")
	}
	if r.submit == nil {
		return nil, errors.New("shortplay: task creation host is not configured")
	}
	return r.submit(userID, shortplayID, req, effect)
}
