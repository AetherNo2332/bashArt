package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrSeedPort = errors.New("Agent execution seed port unavailable")

// Opaque fields roundtrip as Raw. This is one task envelope, not another Run
// or canonical state model. Only the three normalized canonical keys change.
type ExecutionSeed struct {
	Engine, Model, ChannelID            string
	Canonical, ActualCanonical, History json.RawMessage
	AdvertisedNames                     []string
	DisclosureVersion                   int
}
type ExecutionSeedPorts struct {
	StripSystem   func(string) string
	StripMessages func(json.RawMessage) (json.RawMessage, error)
	EligibleTools func() (json.RawMessage, error)
	ToolNames     func(json.RawMessage) ([]string, error)
	Category      func(string) bool
}

func PlanExecutionSeed(input json.RawMessage, version int, p ExecutionSeedPorts) (ExecutionSeed, error) {
	var result ExecutionSeed
	if p.StripSystem == nil || p.StripMessages == nil || p.EligibleTools == nil || p.ToolNames == nil || p.Category == nil {
		return result, ErrSeedPort
	}
	var envelope struct {
		Engine   string                     `json:"agentEngine"`
		History  json.RawMessage            `json:"textHistory"`
		Config   map[string]json.RawMessage `json:"config"`
		Requests struct {
			Canonical json.RawMessage `json:"canonical"`
		} `json:"agentRequests"`
	}
	if err := json.Unmarshal(input, &envelope); err != nil {
		return result, err
	}
	canonical := map[string]json.RawMessage{}
	if len(envelope.Requests.Canonical) > 0 {
		if err := json.Unmarshal(envelope.Requests.Canonical, &canonical); err != nil {
			return result, err
		}
	}
	if canonical == nil {
		canonical = map[string]json.RawMessage{}
	}
	var system string
	if raw := canonical["systemPrompt"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &system); err != nil {
			return result, err
		}
	}
	canonical["systemPrompt"], _ = json.Marshal(p.StripSystem(system))
	messages, err := p.StripMessages(canonical["messages"])
	if err != nil {
		return result, err
	}
	canonical["messages"] = messages
	tools := canonical["tools"]
	names, err := p.ToolNames(tools)
	if err != nil {
		return result, err
	}
	canonical["tools"], err = p.EligibleTools()
	if err != nil {
		return result, err
	}
	result.Canonical, err = json.Marshal(canonical)
	if err != nil {
		return result, err
	}
	result.Engine, result.History, result.ActualCanonical = envelope.Engine, envelope.History, envelope.Requests.Canonical
	if len(result.ActualCanonical) == 0 {
		result.ActualCanonical = json.RawMessage(`{}`)
	}
	result.Model, result.ChannelID = seedConfigString(envelope.Config["model"]), seedConfigString(envelope.Config["channelId"])
	for _, name := range names {
		if p.Category(name) {
			result.AdvertisedNames = names
			result.DisclosureVersion = version
			break
		}
	}
	return result, nil
}
func seedConfigString(raw json.RawMessage) string {
	var value any
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

type ExecutionFirstStepFacts struct {
	TaskID, Model, ChannelID, Operation, Signature string
	EstimatedTokens, SourceBytes, WindowTokens     int
	WindowConfigured                               bool
}
type ExecutionFirstStepPlan struct {
	ActiveTaskID, LastTaskID, Model, ChannelID, Operation, Signature string
	TaskIDs                                                          []string
	Step, EstimatedTokens, SourceBytes, WindowTokens                 int
	WindowKnown                                                      bool
	SkillsEvent                                                      json.RawMessage
}

func PlanExecutionFirstStep(f ExecutionFirstStepFacts, skills []string) ExecutionFirstStepPlan {
	plan := ExecutionFirstStepPlan{ActiveTaskID: f.TaskID, LastTaskID: f.TaskID, TaskIDs: []string{f.TaskID}, Step: 1,
		Model: f.Model, ChannelID: f.ChannelID, Operation: f.Operation, Signature: f.Signature,
		EstimatedTokens: f.EstimatedTokens, SourceBytes: f.SourceBytes, WindowKnown: f.WindowConfigured}
	if f.WindowConfigured {
		plan.WindowTokens = f.WindowTokens
	}
	if len(skills) > 0 {
		plan.SkillsEvent, _ = json.Marshal(struct {
			ToolName string   `json:"toolName"`
			SkillIDs []string `json:"skillIds"`
			Text     string   `json:"text"`
		}{"skills_load", skills, fmt.Sprintf("已启用 %d 个技能，正文将按需读取", len(skills))})
	}
	return plan
}
