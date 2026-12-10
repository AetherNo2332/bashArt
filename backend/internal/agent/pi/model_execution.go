package pi

import (
	"encoding/json"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// ModelStepRequest uses the shared canonical wire JSON without exposing its
// internal map representation. The host decodes it into the core Run codec.
type ModelStepRequest struct {
	Canonical   json.RawMessage               `json:"canonical"`
	HarnessHash string                        `json:"harnessHash,omitempty"`
	Harness     *agentruntime.HarnessSnapshot `json:"harness,omitempty"`
	Sections    []SystemPromptSection         `json:"sections,omitempty"`
}
type ModelStepView struct {
	Decision        string                     `json:"decision,omitempty"`
	ModelLimits     agentruntime.ContextBudget `json:"modelLimits"`
	ProjectedTokens int                        `json:"projectedTokens,omitempty"`
	TaskID          string                     `json:"taskId"`
	Status          string                     `json:"status"`
	TextDraft       string                     `json:"textDraft,omitempty"`
	Result          json.RawMessage            `json:"result,omitempty"`
	Error           string                     `json:"error,omitempty"`
}

// ModelStepPort is a single request's live binding. It never carries a copied
// Service or checkpoint; callbacks operate on the host's one canonical state.
type ModelStepPort interface {
	Open() (*ModelStepView, bool, error)
	Normalize() error
	Fingerprint() (string, error)
	Resume(string) (*ModelStepView, bool, error)
	Gate() error
	Disclose(string) error
	Input() (agentruntime.ContextBudget, error)
	Contract(bool) error
	Project(agentruntime.ContextBudget) (*ModelStepView, error)
	Enqueue() (*ModelStepView, error)
}

func ExecuteModelStep(port ModelStepPort, preflight bool) (*ModelStepView, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	view, opened, err := port.Open()
	if err != nil || !opened {
		return view, err
	}
	if err := port.Normalize(); err != nil {
		return nil, err
	}
	fingerprint, err := port.Fingerprint()
	if err != nil {
		return nil, err
	}
	if view, resumed, err := port.Resume(fingerprint); err != nil || resumed {
		return view, err
	}
	if err := port.Gate(); err != nil {
		return nil, err
	}
	if err := port.Disclose(fingerprint); err != nil {
		return nil, err
	}
	budget, err := port.Input()
	if err != nil {
		return nil, err
	}
	if err := port.Contract(preflight); err != nil {
		return nil, err
	}
	view, err = port.Project(budget)
	if err != nil {
		return nil, err
	}
	if view == nil {
		return nil, ErrRuntimeUnavailable
	}
	if view.Decision == "compact" || preflight {
		return view, nil
	}
	return port.Enqueue()
}
