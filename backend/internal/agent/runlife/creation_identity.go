package runlife

import agentruntime "yingce/backend/internal/agent/runtime"

// IdentityFacts are the creation-time inputs that decide one run's stable
// identity. Scope facts only override the conversation when the caller already
// prepared a scoped draft.
type IdentityFacts struct {
	UserID, ParentID, IdempotencyKey   string
	ScopeConversationID, ScopeParentID string
	HasScope                           bool
}

// RunIdentity is the deterministic identity every downstream stage freezes.
type RunIdentity struct {
	ID, ConversationID, LinkedParentID, Fingerprint string
}

// IdentityPorts keeps parent conversation lookup in the typed persistence
// adapter; a lookup failure falls back to the parent id, matching the legacy
// best-effort inheritance.
type IdentityPorts struct {
	ParentConversation func(userID, runID, parentID string) (string, error)
}

// IdentifyRun owns the run id, conversation linkage and request fingerprint so
// creation cannot drift between the HTTP entry and the scoped message path.
func IdentifyRun(facts IdentityFacts, request agentruntime.CloudAgentRequest, ports IdentityPorts) (RunIdentity, error) {
	id := agentruntime.ExecutionID(facts.UserID, facts.IdempotencyKey)
	conversationID, linkedParentID := id, facts.ParentID
	if facts.ParentID != "" {
		conversationID = facts.ParentID
		if ports.ParentConversation != nil {
			if value, err := ports.ParentConversation(facts.UserID, id, facts.ParentID); err == nil && value != "" {
				conversationID = value
			}
		}
	}
	if facts.HasScope {
		conversationID, linkedParentID = facts.ScopeConversationID, facts.ScopeParentID
	}
	return RunIdentity{
		ID: id, ConversationID: conversationID, LinkedParentID: linkedParentID,
		Fingerprint: agentruntime.Fingerprint(request, facts.ParentID),
	}, nil
}
