package sessiontask

import (
	"encoding/json"
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

type AdmitFacts struct {
	UserID, RunID, Operation, GenerationID, ApprovalID string
	TaskCount                                          int
	Remaining                                          int64
	Media                                              bool
	PinnedRoute                                        *logicalmodel.PinnedRoute
}
type AdmitPorts struct {
	Create     func(*taskapp.Admission, *taskapp.Preparation) (*model.Task, error)
	Failed     func(error) error
	Protect    func(*model.Task) (Input, error)
	Pressure   func(json.RawMessage) error
	Policy     func() error
	MediaError func(error) error
}
type Admitted struct {
	Stopped     bool
	Task        *model.Task
	Preparation *taskapp.Preparation
	Input       Input
}

func Admit(f AdmitFacts, p AdmitPorts) (Admitted, error) {
	var out Admitted
	if p.Create == nil || p.Failed == nil || p.Protect == nil || p.Pressure == nil || p.Policy == nil || p.MediaError == nil {
		return out, ErrUnavailable
	}
	out.Preparation = &taskapp.Preparation{PinnedRoute: f.PinnedRoute}
	admission := &taskapp.Admission{ID: agentruntime.ExecutionID(f.UserID, fmt.Sprintf("%s:task:%d", f.RunID, f.TaskCount)), MaxCharge: f.Remaining, AgentRunID: f.RunID, GenerationID: f.GenerationID, ApprovalID: f.ApprovalID}
	task, err := p.Create(admission, out.Preparation)
	if err != nil {
		out.Stopped = true
		return out, p.Failed(err)
	}
	if task == nil {
		return out, ErrUnavailable
	}
	out.Task = task
	out.Input, err = p.Protect(task)
	if err != nil || out.Input.Stopped {
		out.Stopped = true
		return out, err
	}
	if !f.Media && f.Operation != "cloud_agent_context_compaction" {
		if !validCanonical(out.Input.Canonical) {
			return out, fmt.Errorf("Agent 模型任务缺少可计量的请求信封")
		}
		if err := p.Pressure(out.Input.Canonical); err != nil {
			return out, err
		}
	}
	if out.Preparation.Order != nil {
		task.BillingOrderID = out.Preparation.Order.ID
	}
	err = p.Policy()
	out.Stopped = err != nil
	if err != nil && f.Media {
		err = p.MediaError(err)
	}
	return out, err
}

type FailureFacts struct{ Media, FirstStep bool }
type FailurePorts struct {
	Media    func(error) error
	Refund   func(error) error
	Conflict func(error) bool
	Log      func(error)
	Fail     func(error) error
}

func CreateFailure(f FailureFacts, p FailurePorts, cause error) error {
	if p.Media == nil || p.Refund == nil || p.Conflict == nil || p.Log == nil || p.Fail == nil {
		return ErrUnavailable
	}
	if f.Media {
		return p.Media(cause)
	}
	if !f.FirstStep {
		return p.Fail(cause)
	}
	if err := p.Refund(cause); err != nil && !p.Conflict(err) {
		p.Log(err)
	}
	return cause
}

// Input is the newly created task envelope, never the live checkpoint. It is
// decoded with the legacy numeric semantics before secret protection.
type Input struct {
	Stopped          bool
	Raw, Canonical   json.RawMessage
	Model, ChannelID string
}
type InputPorts struct {
	ValidateMedia func(requested, resolved json.RawMessage) error
	Protect       func(json.RawMessage) (json.RawMessage, error)
	MediaError    func(error) error
}

func ProtectInput(raw json.RawMessage, requested json.RawMessage, media bool, p InputPorts) (Input, error) {
	if p.Protect == nil || p.MediaError == nil || (media && p.ValidateMedia == nil) {
		return Input{}, ErrUnavailable
	}
	input, err := protectInput(raw, requested, media, p)
	input.Stopped = err != nil
	if err != nil && media {
		err = p.MediaError(err)
	}
	return input, err
}
func protectInput(raw, requested json.RawMessage, media bool, p InputPorts) (Input, error) {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return Input{}, err
	}
	resolvedConfig, _ := value["config"].(map[string]any)
	resolved, err := json.Marshal(resolvedConfig)
	if err != nil {
		return Input{}, err
	}
	if media {
		if err := p.ValidateMedia(requested, resolved); err != nil {
			return Input{}, err
		}
	}
	// Match the original Unmarshal/map/Marshal number behavior before the secret
	// owner processes the task; untouched live canonical messages never pass here.
	normalized, err := json.Marshal(value)
	if err != nil {
		return Input{}, err
	}
	protected, err := p.Protect(normalized)
	if err != nil {
		return Input{}, err
	}
	if err := json.Unmarshal(protected, &value); err != nil {
		return Input{}, err
	}
	var canonical json.RawMessage
	if requests, ok := value["agentRequests"].(map[string]any); ok && requests["canonical"] != nil {
		canonical, err = json.Marshal(requests["canonical"])
		if err != nil {
			return Input{}, err
		}
	}
	modelName, channel := "", ""
	if config, ok := value["config"].(map[string]any); ok {
		modelName, _ = config["model"].(string)
		channel, _ = config["channelId"].(string)
	}
	return Input{Raw: protected, Canonical: canonical, Model: modelName, ChannelID: channel}, nil
}

func validCanonical(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var canonical generation.CanonicalAgentRequest
	return json.Unmarshal(raw, &canonical) == nil
}
