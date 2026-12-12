package runlife

import (
	"encoding/json"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type InitialSkill struct{ ID, NativeName, Name, VersionLabel, Version string }
type InitialConversation struct{ Name, ParentID, ParentName string }
type InitialExecution struct {
	UserID, ID, CanvasID, ParentID, ConversationID string
	Request                                        agentruntime.CloudAgentRequest
	HasCapabilities, HasContext                    bool
	DefinitionID                                   string
	ContextVersion                                 int
	Conversation                                   *InitialConversation
	SkillRuntimeMode                               string
	Skills                                         []InitialSkill
	Now                                            time.Time
}
type InitialEvent struct {
	Kind    string
	Payload json.RawMessage
}
type InitialExecutionPort interface {
	ParentTitle(string, string) (string, error)
	Event(InitialEvent) error
}

// NewExecution owns initial row facts and event projection. Parent title reads
// remain best effort as before; conversation facts override inherited titles.
// Save and the sole checkpoint codec stay with the host's existing transaction.
func NewExecution(input InitialExecution, port InitialExecutionPort) (*model.CloudAgentExecution, error) {
	if unavailableLifecyclePort(port) {
		return nil, ErrUnavailable
	}
	now := input.Now
	run := &model.CloudAgentExecution{ID: input.ID, UserID: input.UserID, Status: "queued", Engine: "pi", Revision: 1, CanvasID: input.CanvasID, ParentID: input.ParentID, ConversationID: input.ConversationID, CreatedAt: now, UpdatedAt: now}
	if input.HasCapabilities && input.HasContext {
		scope := agentruntime.BusinessScopeFor(input.Request)
		run.AgentConversationBinding = model.AgentConversationBinding{ScopeType: scope.Type, ScopeID: scope.ID, AgentDefinitionID: input.DefinitionID, AgentContextVersion: input.ContextVersion}
	}
	if input.ParentID != "" {
		if title, err := port.ParentTitle(input.UserID, input.ParentID); err == nil {
			run.Title = title
		}
	}
	if err := initialConversation(run, input.Conversation, port); err != nil {
		return nil, err
	}
	if input.SkillRuntimeMode == agentskill.RuntimeNative {
		for _, skill := range input.Skills {
			if err := initialSkillEvent(skill, port); err != nil {
				return nil, err
			}
		}
	}
	return run, nil
}
func emitInitial(port InitialExecutionPort, kind string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return port.Event(InitialEvent{Kind: kind, Payload: raw})
}
func initialConversation(run *model.CloudAgentExecution, facts *InitialConversation, port InitialExecutionPort) error {
	if facts == nil {
		return nil
	}
	run.Title = facts.Name
	if facts.ParentID == "" {
		return nil
	}
	return emitInitial(port, "conversation_parent", struct {
		ParentID   string `json:"parentConversationId"`
		ParentName string `json:"parentName"`
		ChildID    string `json:"childConversationId"`
	}{facts.ParentID, facts.ParentName, run.ConversationID})
}
func initialSkillEvent(skill InitialSkill, port InitialExecutionPort) error {
	version := kernel.FirstNonEmpty(skill.VersionLabel, skill.Version)
	return emitInitial(port, "native_skill_enabled", struct {
		ID         string `json:"skillId"`
		NativeName string `json:"nativeName"`
		Name       string `json:"skillName"`
		Version    string `json:"version"`
	}{skill.ID, skill.NativeName, skill.Name, version})
}
