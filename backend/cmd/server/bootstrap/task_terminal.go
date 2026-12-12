package bootstrap

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
	terminaladapter "yingce/backend/internal/taskadapters/terminal"
)

type taskTerminalOptions struct {
	Repository *repository.Repository
	Service    *Host
	Replay     func() *taskapp.ReplayService
	Media      func() *taskapp.MediaRuntime
	Metadata   func(model.Task) generation.ExecutionMetadata
}

func newTaskTerminal(o taskTerminalOptions) (*taskruntime.TerminalCoordinator, error) {
	if o.Repository == nil || o.Service == nil || o.Service.ProjectRuntime == nil || o.Service.VideoProcessingRuntime == nil || o.Replay == nil || o.Media == nil || o.Metadata == nil {
		return nil, taskapp.ErrUnavailable
	}
	if o.Replay() == nil || o.Media() == nil {
		return nil, taskapp.ErrUnavailable
	}
	host, err := terminaladapter.NewLifecycle(terminaladapter.LifecycleOptions{
		Replay:         o.Replay,
		Media:          o.Media,
		Log:            o.Service.ProjectLog,
		RegisterOutput: o.Service.ProjectRuntime.RegisterTaskOutputFromTask,
		SettleVideo:    o.Service.VideoProcessingRuntime.SettleVideoProcessingBilling,
	})
	if err != nil {
		return nil, err
	}
	attempts, err := terminaladapter.NewAttemptLogger(terminaladapter.AttemptOptions{
		Store:        taskstore.NewAttemptStore(o.Repository),
		LogAPICall:   o.Service.LogAPICall,
		DecryptInput: o.Service.DecryptTaskInputJSON,
		Metadata:     o.Metadata,
		Capability:   taskmod.CapabilityFromTaskType,
		VisibleError: visibleLogError,
	})
	if err != nil {
		return nil, err
	}
	return taskruntime.NewTerminalCoordinator(o.Repository, o.Service.TaskBillingRuntime(), host, host, host, generation.UserFacingErrorMessage, attempts.Log, taskmod.CapabilityFromTaskType, generation.ProviderRejectedSubmission), nil
}

func visibleLogError(err error) string {
	if err == nil {
		return ""
	}
	return withUserVisibleLogError(err, provider.SafeLogError(err))
}
