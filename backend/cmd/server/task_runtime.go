package main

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
	"yingce/backend/internal/service"
	"yingce/backend/internal/task"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
	dramaadapter "yingce/backend/internal/taskadapters/drama"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
	workergrant "yingce/backend/internal/taskadapters/workergrant"
	"yingce/backend/internal/taskcenter"
)

// taskRuntime 是任务控制面的进程级单例装配。
//
// R6d 的 worker / delivery 必须复用这里的 ControlService，不要再建第二个
// target registry 或控制面实例：lease、grant epoch 和提交路径都要求同一份
// 权威状态。任何一步构造失败都直接返回错误，调用方必须 fail closed。
type taskRuntime struct {
	Control *task.ControlService
	Center  *taskcenter.Service
	Router  *task.SinkRouter
	claim   *task.WorkerClaim
}

// newTaskRuntime 构造控制面、查询适配器、任务中心领域服务和唯一结果路由。
func newTaskRuntime(svc *service.Service, repo *repository.Repository, now func() time.Time) (*taskRuntime, error) {
	if svc == nil || repo == nil {
		return nil, fmt.Errorf("task runtime: service and repository are required")
	}
	if now == nil {
		now = time.Now
	}
	targets, err := buildTaskTargetRegistry(repo, now)
	if err != nil {
		return nil, err
	}
	mode := task.WorkerClaimMode(strings.TrimSpace(os.Getenv("CANVAS_TASK_CLAIM_MODE")))
	if mode == "" {
		mode = task.WorkerClaimModeLegacy
	}
	controlOptions := task.ControlOptions{Repository: repo, Targets: targets, Now: now}
	claimOptions := task.WorkerClaimOptions{Mode: mode, Legacy: legacyTaskClaimer{repo: repo}}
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
		claimOptions.Grants, claimOptions.Tasks = signer, repo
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
	router, err := buildTaskSinkRouter(svc, repo, now)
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
		Repository: repo,
		Control:    control,
		Query:      query,
		Factory:    authz.NewFactory(),
		Now:        now,
	})
	if err != nil {
		return nil, err
	}
	return &taskRuntime{Control: control, Center: center, Router: router, claim: claim}, nil
}

// ClaimWorkerTask 实现 app worker 的可选领取源。模式由组合根固定：
// legacy 只读旧队列表；control 必须先取得签名 grant，只有验证过的空队列
// 才允许回落 legacy 排空存量。
func (r *taskRuntime) ClaimWorkerTask(ctx context.Context, legacyOwner string, legacyLease time.Duration) (task.ClaimedWorkerTask, error) {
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

// Route 是本进程唯一的结果投递入口。路由只按 consumer 分发，租约与目标
// 归属仍由对应 sink 在各自领域内复核；未注册 consumer 必须 fail closed。
func (r *taskRuntime) Route(ctx context.Context, lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if r == nil || r.Router == nil {
		return task.ErrSinkRouterUnavailable
	}
	return r.Router.Route(ctx, lease, envelope)
}

// TaskForExecution 只经 lease 读取执行载荷，供 app worker 在旧领取后补做
// 控制面围栏；不提供裸 task ID 入口。
func (r *taskRuntime) TaskForExecution(ctx context.Context, lease task.ExecutionLease) (task.ExecutionTask, error) {
	if r == nil || r.Control == nil {
		return task.ExecutionTask{}, task.ErrControlUnavailable
	}
	return r.Control.TaskForExecution(ctx, lease)
}

// buildTaskTargetRegistry 注册四个消费者的 target authorizer。任何一个
// authorizer 构造或注册失败都必须中止组合根，不能让控制面带着缺口启动。
func buildTaskTargetRegistry(repo *repository.Repository, now func() time.Time) (*authz.Registry, error) {
	targets := authz.NewRegistry()
	canvasAuthorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo, Now: now})
	if err != nil {
		return nil, fmt.Errorf("task runtime: canvas authorizer: %w", err)
	}
	if err := targets.RegisterTarget(canvasadapter.KindCanvas, canvasAuthorizer); err != nil {
		return nil, fmt.Errorf("task runtime: register canvas target: %w", err)
	}
	ecommerceAuthorizer, err := ecommerceadapter.NewAuthorizer(ecommerceadapter.AuthorizerOptions{Repository: repo, Now: now})
	if err != nil {
		return nil, fmt.Errorf("task runtime: ecommerce authorizer: %w", err)
	}
	if err := targets.RegisterTarget(ecommerceadapter.KindEcommerceProject, ecommerceAuthorizer); err != nil {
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

// buildTaskSinkRouter 构造唯一 SinkRouter，并把四个 consumer 全部注册上。
// canvas/ecommerce 复用 app 已有的 sink 访问器；drama/shortplay 的生产结果
// 写入尚未迁移，先用恒定 fail-closed 的 PendingMaterializer 占位，绝不伪造成功。
func buildTaskSinkRouter(svc *service.Service, repo *repository.Repository, now func() time.Time) (*task.SinkRouter, error) {
	router := task.NewSinkRouter()
	canvasSink, err := svc.CanvasTaskResultSink()
	if err != nil {
		return nil, fmt.Errorf("task runtime: canvas result sink: %w", err)
	}
	if err := router.Register(canvasadapter.ConsumerCanvas, canvasSink); err != nil {
		return nil, fmt.Errorf("task runtime: register canvas sink: %w", err)
	}
	ecommerceSink, err := svc.EcommerceTaskResultSink()
	if err != nil {
		return nil, fmt.Errorf("task runtime: ecommerce result sink: %w", err)
	}
	if err := router.Register(ecommerceadapter.ConsumerEcommerce, ecommerceSink); err != nil {
		return nil, fmt.Errorf("task runtime: register ecommerce sink: %w", err)
	}
	dramaSink, err := dramaadapter.NewResultSink(dramaadapter.SinkOptions{
		Repository:   repo,
		Materializer: dramaadapter.PendingMaterializer{},
		Now:          now,
	})
	if err != nil {
		return nil, fmt.Errorf("task runtime: drama result sink: %w", err)
	}
	if err := router.Register(dramaadapter.ConsumerDrama, dramaSink); err != nil {
		return nil, fmt.Errorf("task runtime: register drama sink: %w", err)
	}
	shortplayMaterializer, err := shortplayadapter.NewMaterializer(svc.ShortplayTaskResultApplier())
	if err != nil {
		return nil, fmt.Errorf("task runtime: shortplay materializer: %w", err)
	}
	shortplaySink, err := shortplayadapter.NewResultSink(shortplayadapter.SinkOptions{
		Repository:   repo,
		Materializer: shortplayMaterializer,
		Now:          now,
	})
	if err != nil {
		return nil, fmt.Errorf("task runtime: shortplay result sink: %w", err)
	}
	if err := router.Register(shortplayadapter.ConsumerShortplay, shortplaySink); err != nil {
		return nil, fmt.Errorf("task runtime: register shortplay sink: %w", err)
	}
	return router, nil
}
