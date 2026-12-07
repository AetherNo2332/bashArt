package main

import (
	"context"
	"fmt"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/task"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
	dramaadapter "yingce/backend/internal/taskadapters/drama"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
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
	control, err := task.NewControlService(task.ControlOptions{
		Repository: repo,
		Targets:    targets,
		Now:        now,
	})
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
	return &taskRuntime{Control: control, Center: center, Router: router}, nil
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
