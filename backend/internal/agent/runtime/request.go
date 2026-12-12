package runtime

import (
	"errors"
	agentprewarm "yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/kernel"
)

// CloudAgentRequest is the shared transport and frozen run input. Business
// interpretation and authorization remain with the injected capability owners.
type CloudAgentRequest struct {
	AgentDefinitionID string         `json:"agentDefinitionId,omitempty"`
	DramaEpisodeID    string         `json:"dramaEpisodeId,omitempty"`
	Scope             *BusinessScope `json:"scope,omitempty"`
	ReasoningMode     string         `json:"reasoningMode,omitempty"`
	CanvasID          string         `json:"canvasId"`
	Prompt            string         `json:"prompt"`
	Workflow          string         `json:"workflow,omitempty"`
	ShortplayEnabled  bool           `json:"shortplayEnabled,omitempty"`
	Model             string         `json:"model,omitempty"`
	LogicalModelID    string         `json:"logicalModelId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelModelKey   string         `json:"channelModelKey,omitempty"`
	VisionEnabled     bool           `json:"visionEnabled,omitempty"`
	MemoryMode        string         `json:"memoryMode,omitempty"`
	WebSearchEnabled  bool           `json:"webSearchEnabled,omitempty"`
	PermissionMode    string         `json:"permissionMode"`
	// ReadOnlyProfile is server-derived, excluded from wire and fingerprints,
	// and rebuilt from the frozen capability directory when loading a run.
	ReadOnlyProfile  bool                      `json:"-"`
	SkillIDs         []string                  `json:"skillIds,omitempty"`
	ContextScope     []string                  `json:"contextScope"`
	FocusNodeIDs     []string                  `json:"focusNodeIds,omitempty"`
	SkillMountChange *agentprewarm.MountChange `json:"skillMountChange,omitempty"`
	Prewarm          CloudAgentPrewarmProgram  `json:"prewarm,omitempty"`
	PrewarmItems     []agentprewarm.Tool       `json:"-"`
	TaskProfile      string                    `json:"taskProfile,omitempty"`
	PresetTools      []string                  `json:"presetTools,omitempty"`
	PresetSkills     []string                  `json:"presetSkills,omitempty"`
	PresetNote       string                    `json:"presetNote,omitempty"`
	Budget           struct {
		MaxCredits         float64 `json:"maxCredits"`
		MaxGenerationTasks int     `json:"maxGenerationTasks,omitempty"`
		MaxVideoSeconds    int     `json:"maxVideoSeconds,omitempty"`
		MaxSteps           int     `json:"maxSteps,omitempty"`
	} `json:"budget"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type AgentConversationSelector struct {
	Scope             BusinessScope
	AgentDefinitionID string
}

func (req CloudAgentRequest) ScopeBusinessType() string {
	if req.Scope != nil {
		return req.Scope.Type
	}
	if req.DramaEpisodeID != "" {
		return "drama"
	}
	return "canvas"
}

// CloudAgentPrewarmProgram owns only the string transport. Compilation and
// read-only effect checking belong to the business command capability.
type CloudAgentPrewarmProgram string

func (p *CloudAgentPrewarmProgram) UnmarshalJSON(data []byte) error {
	program, err := agentprewarm.ParseProgramTransport(data)
	if err != nil {
		var wire *agentprewarm.WireError
		if errors.As(err, &wire) {
			return NewFieldArgumentError(NewArgumentError(kernel.BadAuthRequest(wire.Message)), wire.Field, wire.Issue)
		}
		return err
	}
	*p = CloudAgentPrewarmProgram(program)
	return nil
}

// ArgumentError and FieldArgumentError are shared transport errors so business
// adapters can preserve errors.As classification without owning request DTOs.
type ArgumentError struct{ error }

func (e *ArgumentError) Unwrap() error { return e.error }

type FieldArgumentError struct {
	error
	Field string
	Issue string
}

func (e *FieldArgumentError) Unwrap() error { return e.error }

func NewArgumentError(cause error) *ArgumentError { return &ArgumentError{error: cause} }

func NewFieldArgumentError(cause error, field, issue string) *FieldArgumentError {
	return &FieldArgumentError{error: cause, Field: field, Issue: issue}
}
