package assembly

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"sync"
	"time"

	"bashart/backend/capability/task/delivery"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/toolapi"
	route "bashart/backend/foundation/toolcatalog"
	turncontext "bashart/backend/foundation/turncontext"
	canvasapi "bashart/backend/modules/canvas/api"
	canvashttp "bashart/backend/modules/canvas/surface/http"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
	dramastore "bashart/backend/modules/drama/store"
	dramahttp "bashart/backend/modules/drama/surface/http"
	"bashart/backend/modules/project"
	projectapi "bashart/backend/modules/project/api"
	projectstore "bashart/backend/modules/project/store"
	projecthttp "bashart/backend/modules/project/surface/http"
)

// Compile-time proof that the drama module itself is the delete-arbitration
// reference projection the assembly checker consumes (no adapter).
var _ dramaapi.ResourceReferenceCheck = (*drama.Module)(nil)

// PlatformDeps is the process input to the M1 composition root. Workbench is
// the already accepted W1/S2 wiring; the new business domains hang off the same
// database, identity, assets, billing, policy and HTTP mux without a second
// runtime or a Host object.
type PlatformDeps struct {
	Workbench WorkbenchDeps
	// DramaModels optionally pins a logical model per generation capability
	// (text/image/video). Missing capabilities use the first enabled catalog
	// model in deterministic order; an explicit TaskSubmission model still wins.
	DramaModels map[string]string
	// DramaFFmpeg is the explicitly configured ffmpeg executable used to
	// normalize and concatenate multiple current clips into the final cut.
	// Empty or unavailable fails composition closed; one-clip episodes reuse
	// their existing pinned media without invoking it.
	DramaFFmpeg string
}

// Platform is the one assembled application graph. It embeds the existing
// Workbench so callers keep using Routes/Worker/Slice1/Maintenance unchanged.
type Platform struct {
	*Workbench
	Project *project.Module
	Drama   *drama.Module

	extraWorkers     []*WorkerRuntime
	taskSinks        *delivery.Router
	toolProviders    []toolapi.Provider
	contextProviders []turncontext.Provider
	toolCatalog      *route.T
}

// BuildPlatform constructs the local M1 entry: Workbench plus Project and
// Drama, their production ports, and the surface routes. Agent
// wiring is owned by S4's assembly/agent*.go and attaches to this same graph.
func BuildPlatform(deps PlatformDeps) (*Platform, error) {
	if deps.Workbench.TaskSinks == nil {
		deps.Workbench.TaskSinks = &delivery.Router{}
	}
	wb, err := BuildWorkbench(deps.Workbench)
	if err != nil {
		return nil, err
	}
	taskSinks := wb.TaskSinks
	if taskSinks == nil {
		return nil, fmt.Errorf("platform: task sinks are not wired")
	}
	if err := taskSinks.Register("workbench", platformWorkbenchDeliverySink{}); err != nil {
		return nil, fmt.Errorf("platform: register workbench task sink: %w", err)
	}
	dialect := deps.Workbench.Slice1.SQLDialect
	if dialect == "" {
		dialect = "postgres"
	}
	handle, err := sqldb.Open(deps.Workbench.Slice1.DB, dialect)
	if err != nil {
		return nil, fmt.Errorf("platform: database handle: %w", err)
	}
	now := deps.Workbench.Slice1.Now
	if now == nil {
		now = time.Now
	}
	newID := deps.Workbench.Slice1.NewID
	if newID == nil {
		generator, err := id.New(id.Deps{Now: now, Rand: rand.Reader})
		if err != nil {
			return nil, fmt.Errorf("platform: id generator: %w", err)
		}
		newID = generator.UUIDv7
	}
	slice1 := wb.Slice1

	projectSQL, err := projectstore.New(projectstore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, fmt.Errorf("platform: project store: %w", err)
	}
	occupancy := &platformProjectOccupancy{identity: slice1.Identity, tasks: wb.Task}
	projectModule, err := project.New(projectapi.Deps{
		Store: projectSQL, Assets: &platformProjectAssets{assets: slice1.Assets},
		References: &platformProjectReferences{assets: slice1.Assets},
		Canvases:   &platformProjectCanvases{identity: slice1.Identity, canvas: slice1.Canvas},
		Occupancy:  occupancy,
		Access:     &platformProjectAccess{identity: slice1.Identity},
		Audit:      auditSink{recorder: slice1.Audit}, Now: now, NewID: newID,
	})
	if err != nil {
		return nil, fmt.Errorf("platform: project: %w", err)
	}
	projectHandler, err := projecthttp.New(projecthttp.Deps{
		Service: projectModule, Principal: projectPrincipalResolver(slice1.Identity),
	})
	if err != nil {
		return nil, fmt.Errorf("platform: project HTTP: %w", err)
	}

	dramaSQL, err := dramastore.New(dramastore.Deps{
		DB: handle, Now: now, NewID: newID,
	})
	if err != nil {
		return nil, fmt.Errorf("platform: drama store: %w", err)
	}
	// One linker instance is shared by the task snapshot adapter and the render
	// executor so both register media through the same find-or-create rule and
	// the same process serialization.
	dramaLinker := &dramaAssetLinker{assets: slice1.Assets}
	dramaModule, err := drama.New(dramaapi.Deps{
		Store:    dramaSQL,
		Access:   &platformDramaAccess{identity: slice1.Identity},
		Features: &workbenchFeatureGate{policy: slice1.Policy},
		Projects: &platformDramaProjects{identity: slice1.Identity, gate: projectModule},
		Tasks: &platformDramaTasks{
			identity: slice1.Identity, tasks: wb.Task, models: wb.LogicalModel, preferred: deps.DramaModels,
			linker: dramaLinker,
		},
		Billing: &platformDramaBilling{billing: slice1.Billing},
		Wallet:  &platformDramaWallet{billing: slice1.Billing},
		Assets:  &platformDramaAssets{assets: slice1.Assets},
		Media:   &platformDramaMedia{assets: slice1.Assets},
		Renderer: &platformDramaRenderer{
			assets: slice1.Assets, linker: dramaLinker,
			ffmpeg: deps.DramaFFmpeg,
		},
		Packager: &platformDramaPackager{assets: slice1.Assets},
		Now:      now, NewID: newID,
	})
	if err != nil {
		return nil, fmt.Errorf("platform: drama: %w", err)
	}
	// The assets reference checker was built inside BuildSlice1 before the
	// drama domain existed. Attach the drama projection now, synchronously,
	// before any route or worker starts: resource deletion must never arbitrate
	// against an incomplete reference view. An injected test fake leaves
	// resourceRefs nil and is used unchanged.
	if slice1.resourceRefs != nil {
		slice1.resourceRefs.attachDrama(dramaModule)
	}
	occupancy.drama = dramaModule
	dramaHandler, err := dramahttp.New(dramahttp.Deps{
		Service: dramaModule, Principal: dramaPrincipalResolver(slice1.Identity),
	})
	if err != nil {
		return nil, fmt.Errorf("platform: drama HTTP: %w", err)
	}

	wb.Routes.Handle("/api/projects", projectHandler)
	wb.Routes.Handle("/api/projects/", projectHandler)
	wb.Routes.Handle("/api/admin/projects/summary", projectHandler)
	wb.Routes.Handle("/api/drama/", dramaHandler)

	// Canvas submission reaches the task control plane from the canvas HTTP
	// surface: handler → task → generation. The more specific method+wildcard
	// pattern wins over the /api/canvases/ prefix mounted by BuildSlice1.
	canvasSubmitter, err := canvashttp.NewSubmitHandler(canvashttp.SubmitDeps{
		Submission: slice1.Canvas,
		Tasks:      wb.Task,
		Principal: func(r *http.Request) (canvasapi.Principal, error) {
			return resolveRequestPrincipal(slice1.Identity, r)
		},
		TaskPrincipal: taskPrincipalFromIdentity,
	})
	if err != nil {
		return nil, fmt.Errorf("platform: canvas submission HTTP: %w", err)
	}
	wb.Routes.Handle("POST /api/canvases/{id}/submissions", canvasSubmitter)
	if err := taskSinks.Register("canvas", &platformCanvasDeliverySink{
		identity: slice1.Identity, canvas: slice1.Canvas,
	}); err != nil {
		return nil, fmt.Errorf("platform: register canvas task sink: %w", err)
	}

	if err := taskSinks.Register("drama", &platformDramaDeliverySink{
		identity: slice1.Identity, drama: dramaModule,
	}); err != nil {
		return nil, fmt.Errorf("platform: register drama task sink: %w", err)
	}
	p := &Platform{
		Workbench: wb, Project: projectModule, Drama: dramaModule,
		taskSinks: taskSinks,
	}
	if err := wirePlatformAgentProviders(p); err != nil {
		return nil, err
	}
	if wb.Worker != nil {
		p.extraWorkers = []*WorkerRuntime{
			newConsumerWorker(wb.Worker, "canvas", wb.Worker.workerID+"-canvas"),
			newConsumerWorker(wb.Worker, "drama", wb.Worker.workerID+"-drama"),
		}
	}
	return p, nil
}

// RegisterTaskSink adds another explicitly assembled consumer to the durable
// Task delivery router. BuildPlatform itself registers only the production
// consumers it owns: workbench, canvas and drama. There is no implicit
// "agent" registration here: Agent control leases are claimed through the
// scoped Task control plane and do not use a result sink unless a caller
// explicitly registers one. The shared *delivery.Router is the same instance
// the Task module already holds, so post-construction registration is
// immediately visible to delivery without copying the table.
func (p *Platform) RegisterTaskSink(consumer string, sink delivery.ResultSink) error {
	if p == nil || p.taskSinks == nil {
		return fmt.Errorf("platform: task sinks are not wired")
	}
	return p.taskSinks.Register(consumer, sink)
}

// newConsumerWorker derives a worker for one trusted execution scope. It shares
// the same capability instances and hardened outbound client; only the
// assembly-fixed consumer kind and worker identity differ.
func newConsumerWorker(base *WorkerRuntime, consumerKind, workerID string) *WorkerRuntime {
	return &WorkerRuntime{
		tasks: base.tasks, provider: base.provider, protocol: base.protocol,
		channels: base.channels, generation: base.generation, assets: base.assets,
		billing: base.billing, outbound: base.outbound, now: base.now,
		workerID: workerID, consumerKind: consumerKind, lease: base.lease,
		pollInterval: base.pollInterval, pollTimeout: base.pollTimeout,
		interceptor: base.interceptor, Report: base.Report,
	}
}

// RunAdditionalWorkers runs the non-Workbench consumer workers for Canvas
// and Drama. Refund scanning stays with the primary Workbench worker's Run.
func (p *Platform) RunAdditionalWorkers(ctx context.Context, idle time.Duration) {
	if idle <= 0 {
		idle = 500 * time.Millisecond
	}
	var wg sync.WaitGroup
	for _, worker := range p.extraWorkers {
		w := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				processed, err := w.RunOnce(ctx)
				if err != nil && ctx.Err() == nil {
					w.report(fmt.Errorf("worker %s: %w", w.consumerKind, err))
				}
				if processed {
					continue
				}
				timer := time.NewTimer(idle)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}()
	}
	wg.Wait()
}

// WorkerHandle is the process-lifetime handle for the workers started by
// Platform.StartWorkers. Callers keep it in the assembly root and bound the
// final wait with Wait; a zero value never completes and only returns when ctx
// expires.
type WorkerHandle struct {
	done chan struct{}
}

// StartWorkers runs the primary Workbench worker and the additional consumer
// workers on ctx as one tracked group and returns its lifecycle handle. The
// group closes its done channel only after both loops have returned, so a
// bounded Wait in the shutdown path proves workers drained before the deferred
// DB/Redis closes run.
func (p *Platform) StartWorkers(ctx context.Context, idle time.Duration) *WorkerHandle {
	h := &WorkerHandle{done: make(chan struct{})}
	go func() {
		defer close(h.done)
		var wg sync.WaitGroup
		if p.Workbench != nil && p.Worker != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p.Worker.Run(ctx, idle)
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.RunAdditionalWorkers(ctx, idle)
		}()
		wg.Wait()
	}()
	return h
}

// Wait blocks until every worker started by StartWorkers has returned, or
// until ctx is done (bounded wait). It returns nil once the group has drained.
func (h *WorkerHandle) Wait(ctx context.Context) error {
	if h == nil {
		return nil
	}
	select {
	case <-h.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("assembly: workers did not stop: %w", ctx.Err())
	}
}
