package drama

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
	"yingce/backend/internal/timeline"
)

type TailPort interface {
	StartTail(string, func() error) bool
	TakeTailFailure(string) error
}

type VideoFacts struct {
	TailResourceID string
	DurationMs     int64
	HasAudio       *bool
}

type MediaPort interface {
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	ExtractTail(string, string) (string, error)
	InspectVideo(string, *model.Resource) (VideoFacts, error)
}

type CanvasMediaPort interface {
	RepairResourceDimensions(context.Context, *model.Resource)
	RepairAssetDocument(*model.Asset, assets.AssetDocumentRepair) (bool, error)
	LinkAssetToProject(*model.Asset, string, time.Time) error
	ResolveVoiceProfile(string, string, string, string) (*model.VoiceProfile, error)
}

// JobTaskPort keeps quota, billing hold, authority binding and job CAS in a
// single host transaction. Neither a repository nor a transaction callback
// crosses this boundary.
type JobTaskPort interface {
	CommitJobTask(*model.DramaJob, *model.Task, *model.BillingOrder, ...*model.PlatformSubmission) (*model.Task, error)
	CreateRenderTask(*model.Project, timeline.RenderProject, *model.DramaJob) (*model.Task, bool, error)
	ActiveTaskLimit() (int, error)
}

type JobPorts struct {
	Tails  TailPort
	Media  MediaPort
	Canvas CanvasMediaPort
	Tasks  JobTaskPort
}

func jobPortMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func (p JobPorts) Validate() error {
	for _, v := range []any{p.Tails, p.Media, p.Canvas, p.Tasks} {
		if jobPortMissing(v) {
			return errDramaTaskControlUnavailable
		}
	}
	return nil
}

func (s *Runtime) startDramaTail(id string, work func() error) bool {
	return s.jobs.Tails.StartTail(id, work)
}
func (s *Runtime) takeDramaTailFailure(id string) error { return s.jobs.Tails.TakeTailFailure(id) }
func (s *Runtime) extractDramaTailFrame(userID, id string) (string, error) {
	return s.jobs.Media.ExtractTail(userID, id)
}
func (s *Runtime) inspectDramaVideo(userID string, resource *model.Resource) (VideoFacts, error) {
	return s.jobs.Media.InspectVideo(userID, resource)
}
func (s *Runtime) createDramaRenderTask(project *model.Project, plan timeline.RenderProject, job *model.DramaJob) (*model.Task, bool, error) {
	return s.jobs.Tasks.CreateRenderTask(project, plan, job)
}
func (s *Runtime) PersistJobTask(job *model.DramaJob, row *model.Task, order *model.BillingOrder, submissions ...*model.PlatformSubmission) (*model.Task, error) {
	if s == nil || jobPortMissing(s.jobs.Tasks) {
		return nil, errDramaTaskControlUnavailable
	}
	return s.jobs.Tasks.CommitJobTask(job, row, order, submissions...)
}

func (s *Runtime) CheckCanvasBudget(projectID string) error {
	return s.ensureDramaCanvasBudget(projectID)
}
func (s *Runtime) CheckProjectAccess(userID, projectID string) error {
	_, _, err := s.dramaForUser(userID, projectID)
	return err
}
func (s *Runtime) AdoptDramaSegmentVideoDeferredRaw(userID, projectID, episodeID string, index int, req AdoptDramaSegmentVideoRequest) (json.RawMessage, error) {
	value, err := s.adoptDramaSegmentVideoDeferred(userID, projectID, episodeID, index, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

// ResultApplier has the existing task adapter's narrow result shape.
func (s *Runtime) DramaTaskResultApplier() interface {
	ApplyTaskResult(context.Context, task.ExecutionLease) error
} {
	return dramaTaskResultApplier{runtime: s}
}
