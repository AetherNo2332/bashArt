package runlife

import (
	"encoding/json"
	"fmt"
	"math"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type HoldingInput struct {
	Request           agentruntime.CloudAgentRequest
	History           json.RawMessage
	State             json.RawMessage
	Canonical         json.RawMessage
	System, Reasoning string
	OutputTokens      int
}

func EncodeHoldingInput(input HoldingInput) (json.RawMessage, error) {
	// Wire keys remain identical; arbitrary checkpoint contents stay Raw.
	type options struct {
		Stream          bool `json:"stream"`
		Thinking        bool `json:"thinking"`
		MaxOutputTokens int  `json:"maxOutputTokens"`
	}
	type config struct {
		ChannelID string `json:"channelId"`
		ModelKey  string `json:"channelModelKey"`
		Model     string `json:"model"`
		System    string `json:"systemPrompt"`
	}
	type requests struct {
		Canonical json.RawMessage `json:"canonical"`
	}
	req := input.Request
	model := kernel.FirstNonEmpty(req.ChannelModelKey, req.Model)
	return json.Marshal(struct {
		Mode     string          `json:"mode"`
		Prompt   string          `json:"prompt"`
		History  json.RawMessage `json:"textHistory"`
		Options  options         `json:"textOptions"`
		State    json.RawMessage `json:"cloudAgent"`
		Requests requests        `json:"agentRequests"`
		Config   config          `json:"config"`
		Engine   string          `json:"agentEngine"`
	}{"text", req.Prompt, input.History, options{true, agentcontext.ReasoningEnabled(input.Reasoning), input.OutputTokens}, input.State, requests{input.Canonical}, config{req.ChannelID, req.ChannelModelKey, model, input.System}, "pi"})
}

type HoldingTask struct {
	ProjectID, Type, Operation, Status, Stage string
	MaxCharge                                 int64
}

func HoldingTaskFor(req agentruntime.CloudAgentRequest, creditScale int64) HoldingTask {
	return HoldingTask{ProjectID: agentruntime.TaskProjectID(req), Type: "canvas_text", Operation: "cloud_agent_holding", Status: "holding", Stage: "等待首个模型步提交（本轮报价已预留）", MaxCharge: int64(math.Floor(req.Budget.MaxCredits * float64(creditScale)))}
}

type AdmissionPorts[V any] struct {
	Begin              func() error
	CommitUnavailable  error
	NewExecution       func() error
	PrepareTask        func() error
	Protect            func() error
	RuntimePolicy      func() (int, error)
	Prepared           bool
	Stage              func() (V, error)
	Commit             func() error
	Read               func() (V, error)
	Lookup             func() (Existing[V], error)
	StaleRead          func() (V, error)
	Fingerprint        string
	Classify           func(error) StoreFailure
	StaleParentMessage string
}

func Admit[V any](p AdmissionPorts[V]) (value V, err error) {
	if !p.ready() {
		return value, ErrUnavailable
	}
	if err := p.Begin(); err != nil {
		return value, err
	}
	if err := p.NewExecution(); err != nil {
		return value, fmt.Errorf("new agent execution: %w", err)
	}
	if err := p.PrepareTask(); err != nil {
		return ReplayPreparationFailure(p.Lookup, p.Fingerprint, err)
	}
	if err := p.Protect(); err != nil {
		return value, err
	}
	activeLimit, err := p.RuntimePolicy()
	if err != nil {
		return value, err
	}
	if p.Prepared {
		return p.Stage()
	}
	if p.Commit == nil {
		if p.CommitUnavailable != nil {
			return value, p.CommitUnavailable
		}
		return value, ErrUnavailable
	}
	if err := p.Commit(); err != nil {
		return ResolveStoreFailure(StoreFailurePorts[V]{Lookup: p.Lookup, StaleRead: p.StaleRead, Fingerprint: p.Fingerprint, Classify: p.Classify, ActiveTaskLimit: activeLimit, StaleParentMessage: p.StaleParentMessage}, err)
	}
	value, err = p.Read()
	if err != nil {
		return value, fmt.Errorf("read created agent run: %w", err)
	}
	return value, nil
}
func (p AdmissionPorts[V]) ready() bool {
	return p.Begin != nil && p.NewExecution != nil && p.PrepareTask != nil && p.Protect != nil && p.RuntimePolicy != nil && p.Stage != nil && p.Read != nil && p.Lookup != nil && p.Classify != nil
}
func ReplayPreparationFailure[V any](lookup func() (Existing[V], error), fingerprint string, cause error) (value V, err error) {
	if lookup == nil {
		return value, ErrUnavailable
	}
	existing, readErr := lookup()
	if readErr == nil {
		if existing.Fingerprint == "" || existing.Fingerprint != fingerprint {
			return value, agentruntime.IdempotencyConflict("幂等键已用于不同请求")
		}
		if existing.Read == nil {
			return value, ErrUnavailable
		}
		return existing.Read()
	}
	return value, fmt.Errorf("create agent task: %w", cause)
}
