package pi

import (
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ModelStepAckFacts is the checkpoint projection needed to acknowledge one
// completed model task. TaskState is loaded through the port only after the
// ownership check, matching the original admission order.
type ModelStepAckFacts struct {
	RunStatus    string
	ActiveTaskID string
	TaskID       string
}

type ModelStepAckPorts struct {
	Task  func(string) (ModelStepTaskState, error)
	Clear func() error
}

type ModelStepTaskState struct {
	Status string
}

// AckModelStep acknowledges the model task that produced the current step. A
// terminal or already-acknowledged run is a no-op; a foreign task is rejected
// before the task read; a live task is rejected after it. Clear runs inside the
// host's checkpoint transaction and must save the cleared ActiveTaskID.
func AckModelStep(facts ModelStepAckFacts, p ModelStepAckPorts) error {
	if agentruntime.TerminalStatus(facts.RunStatus) || facts.ActiveTaskID == "" {
		return nil
	}
	if facts.ActiveTaskID != facts.TaskID {
		return kernel.Forbidden("模型任务与当前 Pi 步骤不匹配")
	}
	if p.Task == nil || p.Clear == nil {
		return ErrRuntimeUnavailable
	}
	task, err := p.Task(facts.TaskID)
	if err != nil {
		return err
	}
	if task.Status != string(model.TaskStatusSucceeded) && task.Status != string(model.TaskStatusFailed) && task.Status != string(model.TaskStatusCancelled) {
		return kernel.BadAuthRequest("模型任务尚未结束")
	}
	return p.Clear()
}
