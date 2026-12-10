package runlife

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/capability"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/generation"
)

// PromptInput carries wire facts, never the private checkpoint or host.
type PromptInput struct {
	System                                       string
	Policy                                       agentcontext.PolicySnapshot
	Business                                     promptcontract.BusinessPolicy
	History                                      []generation.TextMessage
	Prompt, EpisodeID, CanvasSummary, MemoryText string
	Tools                                        json.RawMessage
	CacheKey                                     string
}
type PromptResult struct {
	System          string
	Policy          agentcontext.PolicySnapshot
	Rules           []promptcontract.RuleSnapshot
	Canonical       json.RawMessage
	AdvertisedNames []string
}
type canonicalPrompt struct {
	Messages       []json.RawMessage `json:"messages"`
	Tools          json.RawMessage   `json:"tools"`
	ToolChoice     string            `json:"toolChoice"`
	SystemPrompt   string            `json:"systemPrompt"`
	PromptCacheKey string            `json:"promptCacheKey,omitempty"`
}

func BuildPrompt(input PromptInput) (PromptResult, error) {
	system := input.System + input.Business.Suffix
	policy := input.Policy
	agentcontext.RecordSystemSegment(&policy, "business", input.Business.SegmentLabel, input.Business.SegmentText, agentcontext.EstimateTokens)
	canonical := canonicalPrompt{SystemPrompt: system, Tools: input.Tools, ToolChoice: "auto", PromptCacheKey: input.CacheKey, Messages: []json.RawMessage{}}
	for _, message := range agentcontext.CanonicalMessages(agentcontext.CanonicalInput{History: input.History, Prompt: input.Prompt}) {
		raw, err := json.Marshal(message)
		if err != nil {
			return PromptResult{}, err
		}
		canonical.Messages = append(canonical.Messages, raw)
	}
	if input.EpisodeID != "" {
		canonical.Messages = insertPromptFact(canonical.Messages, agentcontext.RenderDramaEpisode(input.EpisodeID), "drama_episode")
	}
	names, err := promptToolNames(input.Tools)
	if err != nil {
		return PromptResult{}, err
	}
	if strings.TrimSpace(input.CanvasSummary) != "" {
		canonical.Messages = insertPromptFact(canonical.Messages, agentcontext.RenderCanvasCatalog(input.CanvasSummary), "canvas_catalog")
	}
	if strings.TrimSpace(input.MemoryText) != "" && !hasPromptSource(canonical.Messages, "agent_memory_doc") {
		canonical.Messages = insertPromptFact(canonical.Messages, input.MemoryText, "agent_memory_doc")
	}
	raw, err := json.Marshal(canonical)
	return PromptResult{System: system, Policy: policy, Rules: input.Business.Rules, Canonical: raw, AdvertisedNames: names}, err
}
func insertPromptFact(messages []json.RawMessage, content, source string) []json.RawMessage {
	if len(messages) == 0 {
		return messages
	}
	raw, _ := json.Marshal(generation.TextMessage{Role: "user", Content: content, AgentContextSource: source})
	out := append([]json.RawMessage{}, messages[:len(messages)-1]...)
	return append(out, raw, messages[len(messages)-1])
}
func promptToolNames(raw json.RawMessage) ([]string, error) {
	var tools []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &tools); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		if tool.Function.Name != "" {
			names = append(names, tool.Function.Name)
		}
	}
	return names, nil
}

type PromptFinishPorts struct {
	Cache       func() error
	Plan        func() error
	Project     func() error
	Prewarm     func() error
	Fingerprint func() error
	Budget      func() error
}

func FinishPrompt(p PromptFinishPorts) error {
	if p.Cache == nil || p.Plan == nil || p.Project == nil || p.Prewarm == nil || p.Fingerprint == nil || p.Budget == nil {
		return ErrUnavailable
	}
	if err := p.Cache(); err != nil {
		return err
	}
	if err := p.Plan(); err != nil {
		return err
	}
	if err := p.Project(); err != nil {
		return err
	}
	if err := p.Prewarm(); err != nil {
		return err
	}
	if err := p.Fingerprint(); err != nil {
		return err
	}
	return p.Budget()
}
func ResolvedFingerprint(request, skills, capabilities json.RawMessage) (string, error) {
	raw, err := json.Marshal(struct {
		Capabilities json.RawMessage `json:"capabilities"`
		Request      json.RawMessage `json:"request"`
		Skills       json.RawMessage `json:"skills"`
	}{capabilities, request, skills})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func CheckInitialBudget(runID string, projected, toolTokens, skillTokens, limit int) error {
	projected += toolTokens + skillTokens
	if projected > limit {
		return capability.BudgetFailure(runID, "context_tokens", "", projected, limit, toolTokens)
	}
	return nil
}

func hasPromptSource(messages []json.RawMessage, source string) bool {
	for _, raw := range messages {
		var message struct {
			Source string `json:"agentContextSource"`
		}
		if json.Unmarshal(raw, &message) == nil && message.Source == source {
			return true
		}
	}
	return false
}
