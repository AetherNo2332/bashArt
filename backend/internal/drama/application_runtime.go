package drama

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/production"
)

var ErrRuntimeUnavailable = errors.New("drama runtime dependencies are unavailable")

// StoreTxPort preserves the repository's atomic write methods. No transaction
// callback or database handle crosses this boundary.
type StoreTxPort interface {
	StorePart0
	StorePart1
	StorePart2
	StorePart3
}
type JobFilter struct{ EpisodeID, CastID, Kind string }
type FilterPort interface{ CancelQueuedDramaJobs(string, JobFilter) error }
type CoordinatorPort interface {
	Acquire(context.Context, string, int, time.Duration) (func(), bool, error)
	AcquireWithWait(context.Context, string, int, time.Duration) (func(), error)
}
type WorkerPort interface {
	RunLoop(func(context.Context)) bool
	RunTask(func()) bool
	IsDraining() bool
	WakeScheduler()
	SchedulerWake() <-chan struct{}
	WakeDispatcher()
}

// PlatformTaskPort is declared in application_platform_port.go.
// ModelPort consumes the model owner's lossless state wire. Its codec remains
// in logicalmodel; callers never reconstruct hidden persistence fields.
type ModelPort interface {
	UserAccess(string) (*logicalmodel.Access, error)
	ModelCatalogStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	PublicLogicalModelsStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	ResolveTaskLogicalModelStateRaw(*logicalmodel.Access, string, json.RawMessage, *logicalmodel.PinnedRoute) (json.RawMessage, error)
	RouteCatalogStateRaw() (json.RawMessage, error)
	CapabilityRaw(ModelChoice) (json.RawMessage, error)
	QuoteLogicalModelRaw(string, string, json.RawMessage) (json.RawMessage, error)
	QuoteChannelModelRaw(string, json.RawMessage) (json.RawMessage, error)
	FrontendModelsEnabled() (bool, error)
	WritingSkill(string, *SkillRef, string) (*production.WritingSkill, error)
}

type Dependencies struct {
	Store         StoreTxPort
	Coordinator   CoordinatorPort
	Worker        WorkerPort
	Models        ModelPort
	DeleteProject func(string, string) error
	Jobs          JobPorts
	PlatformTasks PlatformTaskPort
}

type Runtime struct {
	repo          *store
	coordinator   CoordinatorPort
	worker        WorkerPort
	models        ModelPort
	deleteProject func(string, string) error
	jobs          JobPorts
	platformTasks PlatformTaskPort
}

func nilPort(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return r.IsNil()
	}
	return false
}

func NewRuntime(d Dependencies) (*Runtime, error) {
	if nilPort(d.Store) || nilPort(d.Coordinator) || nilPort(d.Worker) || nilPort(d.Models) || d.DeleteProject == nil || nilPort(d.PlatformTasks) {
		return nil, ErrRuntimeUnavailable
	}
	if err := d.Jobs.Validate(); err != nil {
		return nil, err
	}
	return &Runtime{repo: &store{port: d.Store}, coordinator: d.Coordinator, worker: d.Worker, models: d.Models, deleteProject: d.DeleteProject, jobs: d.Jobs, platformTasks: d.PlatformTasks}, nil
}

type store struct{ port StoreTxPort }
type DramaEpisodePlacement struct {
	AnchorEpisodeID string
	Before          bool
}
type DramaSegmentStat struct {
	EpisodeID                                              string
	Total, PromptReady, VideoReady, VideoGenerated, Failed int64
}
type DramaBillingTotals struct {
	PipelineChargedMicrocredits, PipelineHeldMicrocredits int64
	CanvasChargedMicrocredits, CanvasHeldMicrocredits     int64
}

func (t DramaBillingTotals) ChargedMicrocredits() int64 {
	return t.PipelineChargedMicrocredits + t.CanvasChargedMicrocredits
}
func (t DramaBillingTotals) HeldMicrocredits() int64 {
	return t.PipelineHeldMicrocredits + t.CanvasHeldMicrocredits
}

func (s *Runtime) runWorkerLoop(fn func(context.Context)) bool { return s.worker.RunLoop(fn) }
func (s *Runtime) runWorkerTask(fn func()) bool                { return s.worker.RunTask(fn) }
func (s *Runtime) IsDraining() bool                            { return s.worker.IsDraining() }
func (s *Runtime) wakeDramaScheduler()                         { s.worker.WakeScheduler() }
func (s *Runtime) wakeTaskDispatcher()                         { s.worker.WakeDispatcher() }
