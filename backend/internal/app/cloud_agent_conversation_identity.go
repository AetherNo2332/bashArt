package app

import "yingce/backend/internal/model"

// Conversation identity is frozen before admission and carried as ordinary
// execution facts. It must never rewrite a first-step system policy.
type cloudAgentConversationFacts struct {
	Name       string `json:"name"`
	ParentID   string `json:"parentConversationId,omitempty"`
	ParentName string `json:"parentName,omitempty"`
}

func inheritCloudAgentConversationFacts(draft *cloudAgentRunDraft, parent *cloudAgentRuntime) {
	if parent.RunContext != nil {
		draft.conversationFacts = parent.RunContext.Conversation
	}
}

// The execution and these events are committed by the same admission
// transaction, so there is no separately claimed child awaiting a name update.
func applyCloudAgentConversationIdentity(run *model.CloudAgentExecution, state *cloudAgentRuntime) {
	if state.RunContext == nil || state.RunContext.Conversation == nil {
		return
	}
	facts := state.RunContext.Conversation
	run.Title = facts.Name
	if facts.ParentID != "" {
		state.event(run.ID, "conversation_parent", map[string]any{
			"parentConversationId": facts.ParentID, "parentName": facts.ParentName,
			"childConversationId": run.ConversationID,
		})
	}
}
