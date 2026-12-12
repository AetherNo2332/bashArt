package pi

import (
	"encoding/json"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ModelStepViewFacts is the checkpoint slice that admits one completed model
// task as the current Pi step. CallLimits and MaxOutputBytes are the step's
// frozen output policy, not the live policy read again.
type ModelStepViewFacts struct {
	ActiveTaskID              string
	LastStepTaskID            string
	AssistantCheckpointTaskID string
	ToolBatchTaskID           string
	ActiveTextDraft           string
	MaxOutputBytes            int
	CallLimits                agentruntime.CallLimits
}

// ModelStepTaskView is the persisted task projection needed by the step view.
type ModelStepTaskView struct {
	ID, Status, TextDraft, ResultJSON, Error string
}

// ModelStepViewPorts are bound to the host's live run checkpoint. FailTimeout
// and FailRun commit their failure through the host CAS; FailureText only
// renders the timeout message after that commit succeeds.
type ModelStepViewPorts struct {
	FailTimeout func() error
	FailureText func() (string, string)
	FailRun     func(string) error
}

type modelStepCall struct {
	ID               string `json:"id"`
	Type             string `json:"type,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
	Function         struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ResolveModelStepView checks task ownership, timeout and output limits before
// projecting the worker view. The caller has already ruled out terminal runs.
func ResolveModelStepView(facts ModelStepViewFacts, taskID string, load func(string) (ModelStepTaskView, error), p ModelStepViewPorts) (*ModelStepView, error) {
	if load == nil {
		return nil, ErrRuntimeUnavailable
	}
	if facts.ActiveTaskID != taskID && facts.LastStepTaskID != taskID {
		return nil, kernel.Forbidden("模型任务不属于当前 Pi 步骤")
	}
	task, err := load(taskID)
	if err != nil {
		return nil, err
	}
	terminal := modelStepTaskTerminal(task.Status)
	if terminal && agentruntime.StepTimedOut(agentruntime.TaskFailure{ID: task.ID, Status: task.Status, Error: task.Error}) {
		if p.FailTimeout == nil {
			return nil, ErrRuntimeUnavailable
		}
		if err := p.FailTimeout(); err != nil {
			return nil, err
		}
		text := ""
		if p.FailureText != nil {
			text, _ = p.FailureText()
		}
		return &ModelStepView{TaskID: task.ID, Status: "failed", Error: text}, nil
	}
	if task.Status == string(model.TaskStatusSucceeded) && facts.AssistantCheckpointTaskID != taskID && facts.ToolBatchTaskID != taskID {
		var output struct {
			Calls  []modelStepCall `json:"toolCalls"`
			Legacy []modelStepCall `json:"tool_calls"`
		}
		if err := json.Unmarshal([]byte(task.ResultJSON), &output); err != nil {
			return nil, err
		}
		if message := agentruntime.OutputViolation("", max(len(output.Calls), len(output.Legacy)), facts.MaxOutputBytes, facts.CallLimits); message != "" {
			if p.FailRun == nil {
				return nil, ErrRuntimeUnavailable
			}
			if err := p.FailRun(message); err != nil {
				return nil, err
			}
			return &ModelStepView{TaskID: task.ID, Status: "failed", Error: message}, nil
		}
	}
	draft := facts.ActiveTextDraft
	if draft == "" {
		draft = task.TextDraft
	}
	view := &ModelStepView{TaskID: task.ID, Status: task.Status, TextDraft: draft}
	if terminal {
		view.Result = json.RawMessage(task.ResultJSON)
		view.Error = task.Error
	}
	return view, nil
}

func modelStepTaskTerminal(status string) bool {
	return status == string(model.TaskStatusSucceeded) || status == string(model.TaskStatusFailed) || status == string(model.TaskStatusCancelled)
}
