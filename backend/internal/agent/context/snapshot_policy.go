package context

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/profiles"
	"yingce/backend/internal/agent/promptcontract"
	agentscope "yingce/backend/internal/agent/scope"
	"yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ContextScope struct {
	UserID   string                   `json:"userId"`
	Business agentscope.BusinessScope `json:"business"`
}
type ContextPolicy struct{ MemoryPolicy string }
type MemorySnapshot struct {
	Source   string `json:"source,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	Text     string `json:"text,omitempty"`
}
type ContextSnapshot struct {
	Version     int                          `json:"version"`
	Scope       ContextScope                 `json:"scope"`
	Preferences model.AgentSharedPreferences `json:"preferences"`
	Memory      MemorySnapshot               `json:"memory"`
}

func LoadContext(scope ContextScope, policy ContextPolicy, prefs func(string) (model.AgentSharedPreferences, error), memory func(ContextScope) (MemorySnapshot, error)) (ContextSnapshot, error) {
	if err := (workspace.Scope{OwnerID: scope.UserID, BusinessType: scope.Business.Type, BusinessID: scope.Business.ID}).Validate(); err != nil {
		return ContextSnapshot{}, kernel.BadAuthRequest("Agent 上下文缺少明确业务范围")
	}
	if prefs == nil {
		return ContextSnapshot{}, kernel.Forbidden("Agent 上下文依赖不可用")
	}
	p, err := prefs(scope.UserID)
	if err != nil {
		return ContextSnapshot{}, err
	}
	snapshot := ContextSnapshot{Version: profiles.ContextContractVersion, Scope: scope, Preferences: p}
	switch policy.MemoryPolicy {
	case "", "off":
		snapshot.Memory.Mode = model.AgentMemoryDocumentModeOff
	case "scope":
		if memory == nil {
			return ContextSnapshot{}, kernel.Forbidden("Agent 记忆依赖不可用")
		}
		snapshot.Memory, err = memory(scope)
	default:
		return ContextSnapshot{}, kernel.BadAuthRequest("Agent 记忆策略无效")
	}
	return snapshot, err
}
func RequireIsolated(snapshot *ContextSnapshot, userID string, scope agentscope.BusinessScope) error {
	if snapshot != nil {
		isolated := profiles.ContextSnapshotScope{Version: snapshot.Version, UserID: snapshot.Scope.UserID, BusinessType: snapshot.Scope.Business.Type, BusinessID: snapshot.Scope.Business.ID}
		if isolated.MatchesIsolatedContext(userID, scope.Type, scope.ID) {
			return nil
		}
	}
	err := kernel.NewAppError(409, "该会话使用旧版或无效的上下文合同，请新建会话")
	err.Reason = "agent_context_new_conversation_required"
	return err
}

type DraftSnapshot[C, M any] struct {
	Version          int                      `json:"version"`
	UserInstructions *UserInstructionSnapshot `json:"userInstructions,omitempty"`
	CanvasCatalog    string                   `json:"canvasCatalog,omitempty"`
	DramaEpisodeID   string                   `json:"dramaEpisodeId,omitempty"`
	Memory           M                        `json:"memory,omitempty"`
	Conversation     *C                       `json:"conversation,omitempty"`
}
type DraftFacts[C, M any] struct {
	UserID                        string
	Business                      agentscope.BusinessScope
	CanvasCatalog, DramaEpisodeID string
	Memory                        M
	Conversation, Override        *C
	Preferences                   model.AgentSharedPreferences
	WorkspaceRevision             int64
	WorkspaceText                 string
}

func FreezeDraft[C, M any](f DraftFacts[C, M]) *DraftSnapshot[C, M] {
	s := &DraftSnapshot[C, M]{Version: RunContextVersion, CanvasCatalog: strings.TrimSpace(f.CanvasCatalog), DramaEpisodeID: f.DramaEpisodeID, Memory: f.Memory, Conversation: f.Conversation}
	if f.Override != nil {
		s.Conversation = f.Override
	}
	p := f.Preferences
	p.Revision = 0
	var rules *promptcontract.RuleSnapshot
	if strings.TrimSpace(f.WorkspaceText) != "" {
		rules = &promptcontract.RuleSnapshot{Source: "canvas", Revision: f.WorkspaceRevision, Text: f.WorkspaceText}
	}
	if p != (model.AgentSharedPreferences{}) || rules != nil {
		s.UserInstructions = &UserInstructionSnapshot{Version: RunContextVersion, Scope: InstructionScope{UserID: f.UserID, Business: f.Business}, Preferences: p, CanvasRules: rules}
	}
	return s
}

type ExecutionBudget struct {
	MaxCredits         float64 `json:"maxCredits,omitempty"`
	MaxGenerationTasks int     `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int     `json:"maxVideoSeconds,omitempty"`
	MaxSteps           int     `json:"maxSteps,omitempty"`
}
type ExecutionPayload[C any] struct {
	Source           string          `json:"source"`
	PermissionMode   string          `json:"permissionMode"`
	ReasoningMode    string          `json:"reasoningMode"`
	BusinessType     string          `json:"businessType"`
	Budget           ExecutionBudget `json:"budget"`
	DramaEpisodeID   string          `json:"dramaEpisodeId,omitempty"`
	DramaReadPath    string          `json:"dramaReadPath,omitempty"`
	SkillRuntimeMode string          `json:"skillRuntimeMode,omitempty"`
	MaxOutputBytes   int             `json:"maxOutputBytes"`
	Conversation     *C              `json:"conversation,omitempty"`
}

func RenderExecution[C any](payload ExecutionPayload[C]) string {
	payload.Source = "go_run_state"
	if payload.DramaEpisodeID != "" {
		payload.DramaReadPath = "drama:episode/" + payload.DramaEpisodeID
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return ExecutionSnapshotPrefix + string(raw)
}
func RunContents(instructions *UserInstructionSnapshot, catalog, episode, memory, fallback, execution string) map[string]string {
	contents := map[string]string{SourceExecution: execution}
	if text, ok := RenderUserInstructions(instructions); ok {
		contents[SourceUserInstructions] = text
	}
	if strings.TrimSpace(catalog) != "" {
		contents["canvas_catalog"] = RenderCanvasCatalog(catalog)
	}
	if strings.TrimSpace(episode) != "" {
		contents["drama_episode"] = RenderDramaEpisode(episode)
	}
	if strings.TrimSpace(memory) == "" {
		memory = fallback
	}
	if text := strings.TrimSpace(memory); text != "" {
		contents["agent_memory_doc"] = text
	}
	return contents
}
