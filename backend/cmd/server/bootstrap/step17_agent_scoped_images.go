package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/repository"
)

type step17AgentImageStore struct {
	repo      *repository.Repository
	character func(*repository.Repository, string, string, json.RawMessage) (string, error)
}

func (s *step17AgentImageStore) ScopedResource(userID, id string) (vision.ScopedResource, error) {
	v, err := s.repo.ResourceForUser(userID, id)
	if err != nil {
		return vision.ScopedResource{}, err
	}
	return vision.ScopedResource{Status: string(v.Status), MimeType: v.MimeType, Size: v.Size, Width: v.Width, Height: v.Height}, nil
}
func (s *step17AgentImageStore) ScopeKeys(userID, business, id string) (map[string]bool, error) {
	authorized := map[string]bool{}
	if business != "canvas" {
		return authorized, nil
	}
	canvas, _, doc, err := s.repo.CanvasDocumentMap(userID, id)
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
		if s.character != nil {
			raw, err := json.Marshal(node)
			if err != nil {
				return nil, err
			}
			key, err := s.character(s.repo, userID, canvas.ProjectID, raw)
			if err == nil && key != "" {
				authorized[key] = true
			}
		}
	}
	return authorized, nil
}

var _ vision.ScopedStore = (*step17AgentImageStore)(nil)

// Character resolution and readiness checks stay in the existing owners;
// this host only supplies the current store and projects the resulting key.
func step17AgentCharacterImageKey(tx *repository.Repository, userID, projectID string, raw json.RawMessage) (string, error) {
	if tx == nil {
		return "", vision.ErrScopedUnavailable
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return "", err
	}
	if !canvasruntime.CloudAgentCharacterNode(node) {
		return "", nil
	}
	reference, _, err := canvasruntime.MediaReference(tx, userID, projectID, raw, step17MediaCharacterHost{})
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

func newStep17AgentImages(repo *repository.Repository, character func(*repository.Repository, string, string, json.RawMessage) (string, error)) (*vision.ScopedRuntime, error) {
	if repo == nil || character == nil {
		return nil, vision.ErrScopedUnavailable
	}
	store := &step17AgentImageStore{repo: repo, character: character}
	return vision.NewScopedRuntime(store, store), nil
}

func cloudAgentCanonicalImageKeys(canonical *canonicalAgentRequest) []string {
	if canonical == nil {
		return nil
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return nil
	}
	return pi.CanonicalImageKeys(raw)
}
func (s *Host) cloudAgentImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, isolated ...bool) ([]providerMedia, error) {
	var authorized map[string]bool
	if len(isolated) > 0 && isolated[0] && len(cloudAgentCanonicalImageKeys(canonical)) > 0 {
		var err error
		authorized, err = s.agentScopedImageKeys(userID, agentBusinessScope(req))
		if err != nil {
			return nil, err
		}
	}
	return s.cloudAgentAuthorizedImageReferences(userID, req, canonical, authorized)
}
func (s *Host) cloudAgentAuthorizedImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, authorized map[string]bool) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	if len(keys) == 0 {
		return nil, nil
	}
	limits, err := s.cloudAgentVisionReferences(req)
	if err != nil {
		return nil, err
	}
	return s.AgentImageRuntime.References(userID, keys, authorized, vision.ImageLimits{MaxImages: limits.MaxImages, MaxImageBytes: limits.MaxImageBytes})
}
func (s *Host) agentScopedImageKeys(userID string, scope AgentBusinessScope) (map[string]bool, error) {
	return s.AgentImageRuntime.Keys(userID, scope.Type, scope.ID)
}
