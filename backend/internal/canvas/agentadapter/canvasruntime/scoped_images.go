package canvasruntime

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/repository"
)

// ScopedImageStore resolves the caller's ready resources and the exact canvas
// node bindings that authorize them. Character keys stay owned by the existing
// media reference contract; this adapter only projects the resulting key.
type ScopedImageStore struct {
	Repo      *repository.Repository
	Character func(*repository.Repository, string, string, json.RawMessage) (string, error)
}

func (s *ScopedImageStore) ScopedResource(userID, id string) (vision.ScopedResource, error) {
	value, err := s.Repo.ResourceForUser(userID, id)
	if err != nil {
		return vision.ScopedResource{}, err
	}
	return vision.ScopedResource{Status: string(value.Status), MimeType: value.MimeType, Size: value.Size, Width: value.Width, Height: value.Height}, nil
}

func (s *ScopedImageStore) ScopeKeys(userID, business, id string) (map[string]bool, error) {
	authorized := map[string]bool{}
	if business != "canvas" {
		return authorized, nil
	}
	canvas, _, doc, err := s.Repo.CanvasDocumentMap(userID, id)
	if err != nil {
		return nil, err
	}
	nodes, _ := doc["nodes"].([]any)
	for _, value := range nodes {
		node, _ := value.(map[string]any)
		meta, _ := node["metadata"].(map[string]any)
		key, _ := meta["storageKey"].(string)
		if strings.HasPrefix(key, "resource:") {
			authorized[key] = true
		}
		if s.Character != nil {
			raw, err := json.Marshal(node)
			if err != nil {
				return nil, err
			}
			key, err := s.Character(s.Repo, userID, canvas.ProjectID, raw)
			if err == nil && key != "" {
				authorized[key] = true
			}
		}
	}
	return authorized, nil
}

var _ vision.ScopedStore = (*ScopedImageStore)(nil)

// ScopedImages binds the store and scope authorities for a scoped vision run.
func ScopedImages(repo *repository.Repository, character func(*repository.Repository, string, string, json.RawMessage) (string, error)) (*vision.ScopedRuntime, error) {
	if repo == nil || character == nil {
		return nil, vision.ErrScopedUnavailable
	}
	store := &ScopedImageStore{Repo: repo, Character: character}
	return vision.NewScopedRuntime(store, store), nil
}

// CharacterImageKey is the read-side character binding used by scoped image
// authorization. Creation and readiness checks remain in their existing owners.
func CharacterImageKey(tx *repository.Repository, userID, projectID string, raw json.RawMessage, character MediaCharacterHost) (string, error) {
	if tx == nil {
		return "", vision.ErrScopedUnavailable
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return "", err
	}
	if !CloudAgentCharacterNode(node) {
		return "", nil
	}
	reference, _, err := MediaReference(tx, userID, projectID, raw, character)
	if err != nil {
		return "", err
	}
	var result struct {
		StorageKey string `json:"storageKey"`
	}
	if err := json.Unmarshal(reference, &result); err != nil {
		return "", err
	}
	return strings.TrimSpace(result.StorageKey), nil
}
