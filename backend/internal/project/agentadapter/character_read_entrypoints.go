package agentadapter

import (
	"encoding/json"
	"yingce/backend/internal/repository"
)

// ResolveNode is the owner read entry point for a persisted canvas character.
// It selects the immutable card reader; no caller constructs a write host.
func ResolveNode(repo *repository.Repository, userID string, node json.RawMessage) (*Character, error) {
	var value struct {
		Metadata json.RawMessage `json:"metadata"`
	}
	if err := json.Unmarshal(node, &value); err != nil {
		return nil, err
	}
	return Resolve(repo, userID, value.Metadata, CharacterReadHost{})
}
