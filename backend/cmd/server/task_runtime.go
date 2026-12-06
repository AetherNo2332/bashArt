package main

import (
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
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
}

// newTaskRuntime 构造控制面、查询适配器和任务中心领域服务。
func newTaskRuntime(repo *repository.Repository, now func() time.Time) (*taskRuntime, error) {
	control, err := task.NewControlService(task.ControlOptions{
		Repository: repo,
		Targets:    authz.NewRegistry(),
		Now:        now,
	})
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
	return &taskRuntime{Control: control, Center: center}, nil
}
