package bootstrap

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

type legacyFixtureStep15Workbench struct {
	*Host
	repo *repository.Repository
}

func (h legacyFixtureStep15Workbench) ResolveWorkbenchTask(user string, req workbench.TaskInput) (*workbench.TaskResolution, error) {
	return workbench.New(h.repo, nil, nil).ResolveTask(user, req)
}
func (h legacyFixtureStep15Workbench) WorkbenchTasks(user, kind string, active bool, limit int) ([]task.Summary, error) {
	return h.TasksWithOptions(user, TaskListOptions{Limit: limit, ActiveOnly: active, WorkbenchKind: kind})
}

var _ *model.Task
