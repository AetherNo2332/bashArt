package main

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

type step15Workbench struct {
	*service.Service
	repo *repository.Repository
}

func (h step15Workbench) ResolveWorkbenchTask(user string, req workbench.TaskInput) (*workbench.TaskResolution, error) {
	return workbench.New(h.repo, nil, nil).ResolveTask(user, req)
}
func (h step15Workbench) WorkbenchTasks(user, kind string, active bool, limit int) ([]task.Summary, error) {
	return h.TasksWithOptions(user, service.TaskListOptions{Limit: limit, ActiveOnly: active, WorkbenchKind: kind})
}

var _ *model.Task
