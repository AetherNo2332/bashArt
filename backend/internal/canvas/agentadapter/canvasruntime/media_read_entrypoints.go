package canvasruntime

import (
	"encoding/json"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

// ReadMediaReference uses the immutable project card owner. Write-capable
// character hosts are installed only by the composition root.
func ReadMediaReference(repo *repository.Repository, userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	var value map[string]any
	if err := json.Unmarshal(node, &value); err != nil {
		return nil, "", err
	}
	ref, field, err := cloudAgentMediaReference(repo, userID, projectID, value, projectagent.CharacterReadHost{})
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(ref)
	return raw, field, err
}
