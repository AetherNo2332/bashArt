package bootstrap

import (
	creationadapter "yingce/backend/internal/creationplatform/adapters"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// Both ports reference the single injected task runtime, including when the
// creation runtime is composed before the task runtime field is assigned.
type creationTasks struct {
	svc     *Host
	Runtime func() *taskapp.Runtime
}

func (a creationTasks) ports() creationadapter.TaskPorts {
	ports := creationadapter.TaskPorts{Runtime: a.Runtime}
	if a.svc != nil && a.svc.DramaApplication != nil {
		ports.Drama = a.svc.DramaApplication
	}
	return ports
}

func (a creationTasks) PrepareCreationTask(user string, req cpapp.TaskRequest, admission *cpapp.Admission, canvasID string) (cpapp.PreparedTask, error) {
	return a.ports().PrepareCreationTask(user, req, admission, canvasID)
}

func (a creationTasks) CommitCreationPlatformTask(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission, drama *model.DramaJob) error {
	return a.ports().CommitCreationPlatformTask(t, o, s, drama)
}
