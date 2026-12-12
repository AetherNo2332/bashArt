package taskstore

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
	dramaadapter "yingce/backend/internal/taskadapters/drama"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
	workergrant "yingce/backend/internal/taskadapters/workergrant"
	"yingce/backend/internal/taskcenter"
)

// TaskRuntime is the process-level task control-plane assembly. Control,
// Center and Router are the single authority and query instances published to
// the composition root; claim is the worker-facing source over them.
type TaskRuntime struct {
	Control *task.ControlService
	Center  *taskcenter.Service
	Router  *task.SinkRouter
	claim   *task.WorkerClaim
}

// TaskRuntimeOptions wires the runtime. Repository and the consumer sinks are
// mandatory; a missing sink fails construction instead of starting a control
// plane with an unregistered consumer.
type TaskRuntimeOptions struct {
	Repository             *repository.Repository
	Now                    func() time.Time
	CanvasSink             task.ResultSink
	EcommerceMaterializer  ecommerceadapter.Materializer
	DramaResultApplier     dramaadapter.ResultApplier
	ShortplayResultApplier shortplayadapter.ResultApplier
}

// NewTaskRuntime constructs the control plane, query adapter, task center and
// unique result router over one repository. Construction is fail-closed: any
// missing target authorizer, worker grant verifier or sink aborts the graph.
func NewTaskRuntime(o TaskRuntimeOptions) (*TaskRuntime, error) {
	if o.Repository == nil {
		return nil, fmt.Errorf("task runtime: repository is required")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	o.Now = now
	targets, err := buildTaskTargetRegistry(o.Repository, now)
	if err != nil {
		return nil, err
	}
	mode := task.WorkerClaimMode(strings.TrimSpace(os.Getenv("CANVAS_TASK_CLAIM_MODE")))
	if mode == "" {
		mode = task.WorkerClaimModeLegacy
	}
	controlOptions := task.ControlOptions{Repository: o.Repository, Targets: targets, Now: now}
	claimOptions := task.WorkerClaimOptions{Mode: mode, Legacy: legacyTaskClaimer{repo: o.Repository}}
	if mode == task.WorkerClaimModeControl {
		workerID := strings.TrimSpace(os.Getenv("CANVAS_TASK_WORKER_ID"))
		if workerID == "" {
			host, _ := os.Hostname()
			workerID = fmt.Sprintf("%s-%d", host, os.Getpid())
		}
		signer, err := worker.NewTaskGrantSigner(worker.TaskGrantSignerOptions{
			SigningKey:   []byte(os.Getenv("CANVAS_TASK_WORKER_GRANT_KEY")),
			AcceptedKeys: taskWorkerAcceptedKeys(os.Getenv("CANVAS_TASK_WORKER_GRANT_ACCEPTED_KEYS")),
			Policy: worker.TaskGrantPolicy{
				WorkerID:  workerID,
				Consumers: taskWorkerConsumers(os.Getenv("CANVAS_TASK_WORKER_CONSUMERS")),
				TTL:       taskWorkerDuration(os.Getenv("CANVAS_TASK_WORKER_GRANT_TTL"), 10*time.Minute),
			},
			Now: now,
		})
		if err != nil {
			return nil, fmt.Errorf("task runtime: task worker grant: %w", err)
		}
		verifier, err := workergrant.NewVerifier(signer)
		if err != nil {
			return nil, err
		}
		controlOptions.Workers = verifier
		claimOptions.Grants, claimOptions.Tasks = signer, o.Repository
	}
	control, err := task.NewControlService(controlOptions)
	if err != nil {
		return nil, err
	}
	if mode == task.WorkerClaimModeControl {
		claimOptions.Control = control
	}
	claim, err := task.NewWorkerClaim(claimOptions)
	if err != nil {
		return nil, err
	}
	router, err := buildTaskSinkRouter(o)
	if err != nil {
		return nil, err
	}
	scopes := authz.NewScopeRegistry()
	if err := scopes.RegisterScope(authz.ScopeUser, authz.NewPrincipalScopeResolver(authz.PrincipalScopeOptions{Now: now})); err != nil {
		return nil, err
	}
	query, err := taskcenterquery.NewQueryAdapter(taskcenterquery.Options{
		ControlPlane: control,
		Scopes:       scopes,
		Now:          now,
	})
	if err != nil {
		return nil, err
	}
	center, err := taskcenter.New(taskcenter.Options{
		Repository: o.Repository,
		Control:    control,
		Query:      query,
		Factory:    authz.NewFactory(),
		Now:        now,
	})
	if err != nil {
		return nil, err
	}
	return &TaskRuntime{Control: control, Center: center, Router: router, claim: claim}, nil
}

// ClaimWorkerTask implements the app worker's optional claim source. The mode
// is fixed by the composition root: legacy reads only the polling queue;
// control requires a signed grant and only a verified empty queue may drain the
// legacy backlog.
func (r *TaskRuntime) ClaimWorkerTask(ctx context.Context, legacyOwner string, legacyLease time.Duration) (task.ClaimedWorkerTask, error) {
	if r == nil || r.claim == nil {
		return task.ClaimedWorkerTask{}, task.ErrWorkerClaimUnavailable
	}
	return r.claim.ClaimWorkerTask(ctx, legacyOwner, legacyLease)
}

type legacyTaskClaimer struct{ repo *repository.Repository }

func (l legacyTaskClaimer) ClaimNextTask(ctx context.Context, owner string, leaseDuration time.Duration) (*model.Task, error) {
	return l.repo.WithContext(ctx).ClaimNextTask(owner, leaseDuration)
}

func taskWorkerConsumers(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{"canvas", "drama", "shortplay", "ecommerce"}
	}
	parts := strings.Split(value, ",")
	consumers := make([]string, 0, len(parts))
	for _, part := range parts {
		if consumer := strings.TrimSpace(part); consumer != "" {
			consumers = append(consumers, consumer)
		}
	}
	return consumers
}

func taskWorkerDuration(value string, fallback time.Duration) time.Duration {
	if parsed, err := time.ParseDuration(strings.TrimSpace(value)); err == nil && parsed > 0 {
		return parsed
	}
	return fallback
}

func taskWorkerAcceptedKeys(value string) [][]byte {
	var keys [][]byte
	for _, part := range strings.Split(value, ",") {
		if key := strings.TrimSpace(part); len(key) >= 32 {
			keys = append(keys, []byte(key))
		}
	}
	return keys
}

// Route is the process's only result delivery entry. Routing dispatches by
// consumer; lease and target authority stay in each sink's domain. An
// unregistered consumer fails closed.
func (r *TaskRuntime) Route(ctx context.Context, lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if r == nil || r.Router == nil {
		return task.ErrSinkRouterUnavailable
	}
	return r.Router.Route(ctx, lease, envelope)
}

// TaskForExecution reads the execution payload only through the lease, for the
// app worker's post-claim control-plane fence. It exposes no bare task ID.
func (r *TaskRuntime) TaskForExecution(ctx context.Context, lease task.ExecutionLease) (task.ExecutionTask, error) {
	if r == nil || r.Control == nil {
		return task.ExecutionTask{}, task.ErrControlUnavailable
	}
	return r.Control.TaskForExecution(ctx, lease)
}

// buildTaskTargetRegistry registers all four consumer target authorizers. A
// construction or registration failure aborts the composition root so the
// control plane never starts with an authorization gap.
func buildTaskTargetRegistry(repo *repository.Repository, now func() time.Time) (*authz.Registry, error) {
	targets := authz.NewRegistry()
	canvasAuthorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo, Now: now})
	if err != nil {
		return nil, fmt.Errorf("task runtime: canvas authorizer: %w", err)
	}
	if err := targets.RegisterTarget(canvasadapter.KindCanvas, canvasAuthorizer); err != nil {
		return nil, fmt.Errorf("task runtime: register canvas target: %w", err)
	}
	if err := ecommerceadapter.RegisterTarget(targets, repo, now, 0); err != nil {
		return nil, fmt.Errorf("task runtime: register ecommerce target: %w", err)
	}
	dramaAuthorizer, err := dramaadapter.NewAuthorizer(dramaadapter.AuthorizerOptions{Repository: repo, Now: now})
	if err != nil {
		return nil, fmt.Errorf("task runtime: drama authorizer: %w", err)
	}
	if err := targets.RegisterTarget(dramaadapter.KindDramaProject, dramaAuthorizer); err != nil {
		return nil, fmt.Errorf("task runtime: register drama target: %w", err)
	}
	shortplayAuthorizer, err := shortplayadapter.NewAuthorizer(shortplayadapter.AuthorizerOptions{Repository: repo, Now: now})
	if err != nil {
		return nil, fmt.Errorf("task runtime: shortplay authorizer: %w", err)
	}
	if err := targets.RegisterTarget(shortplayadapter.KindShortplay, shortplayAuthorizer); err != nil {
		return nil, fmt.Errorf("task runtime: register shortplay target: %w", err)
	}
	return targets, nil
}

// buildTaskSinkRouter constructs the unique SinkRouter and registers all four
// consumers. Canvas and ecommerce writers come from the composition root's
// existing materializers; drama and shortplay replace the fail-closed
// placeholder with their domain result appliers.
func buildTaskSinkRouter(o TaskRuntimeOptions) (*task.SinkRouter, error) {
	router := task.NewSinkRouter()
	if o.CanvasSink == nil {
		return nil, fmt.Errorf("task runtime: canvas result sink: %w", task.ErrSinkRequired)
	}
	if err := router.Register(canvasadapter.ConsumerCanvas, o.CanvasSink); err != nil {
		return nil, fmt.Errorf("task runtime: register canvas sink: %w", err)
	}
	ecommerceSink, _, err := ecommerceadapter.BuildResultSink(o.Repository, o.EcommerceMaterializer, o.Now)
	if err != nil {
		return nil, fmt.Errorf("task runtime: ecommerce result sink: %w", err)
	}
	if err := router.Register(ecommerceadapter.ConsumerEcommerce, ecommerceSink); err != nil {
		return nil, fmt.Errorf("task runtime: register ecommerce sink: %w", err)
	}
	dramaMaterializer, err := dramaadapter.NewMaterializer(o.DramaResultApplier)
	if err != nil {
		return nil, fmt.Errorf("task runtime: drama materializer: %w", err)
	}
	dramaSink, err := dramaadapter.NewResultSink(dramaadapter.SinkOptions{
		Repository:   o.Repository,
		Materializer: dramaMaterializer,
		Now:          o.Now,
	})
	if err != nil {
		return nil, fmt.Errorf("task runtime: drama result sink: %w", err)
	}
	if err := router.Register(dramaadapter.ConsumerDrama, dramaSink); err != nil {
		return nil, fmt.Errorf("task runtime: register drama sink: %w", err)
	}
	shortplayMaterializer, err := shortplayadapter.NewMaterializer(o.ShortplayResultApplier)
	if err != nil {
		return nil, fmt.Errorf("task runtime: shortplay materializer: %w", err)
	}
	shortplaySink, err := shortplayadapter.NewResultSink(shortplayadapter.SinkOptions{
		Repository:   o.Repository,
		Materializer: shortplayMaterializer,
		Now:          o.Now,
	})
	if err != nil {
		return nil, fmt.Errorf("task runtime: shortplay result sink: %w", err)
	}
	if err := router.Register(shortplayadapter.ConsumerShortplay, shortplaySink); err != nil {
		return nil, fmt.Errorf("task runtime: register shortplay sink: %w", err)
	}
	return router, nil
}
