package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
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

func (s *Host) piModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	if state.VisionRequestTail {
		return s.piProjectVisionTail(run, state, canonical)
	}
	return s.piLegacyModelStepImageReferences(run, state, canonical)
}

func (s *Host) piLegacyModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	var authorized map[string]bool
	var refs []providerMedia
	scope := agentBusinessScope(state.Request)
	err := pi.ProjectLegacyVision(pi.VisionLegacyFacts{ImageCount: len(keys), Scoped: state.Context != nil, CanRedact: scope.Type == "canvas" && run.ParentID != "", Budget: pi.VisionBudget{MaxImages: state.VisionBatchBudget.MaxImages, MaxCost: state.VisionBatchBudget.MaxCost}}, pi.VisionLegacyPorts{
		Authorize: func() error { var err error; authorized, err = s.agentScopedImageKeys(run.UserID, scope); return err },
		RedactHistorical: func() error {
			if !piHasUnboundImage(keys, authorized) {
				return nil
			}
			historical, err := s.piHistoricalCanvasImages(run)
			if err != nil {
				return err
			}
			*canonical, err = projectUnboundPiHistoricalImages(*canonical, historical, authorized)
			return err
		},
		Budget: func() (pi.VisionBudget, error) {
			budget, err := s.cloudAgentVisionBatchBudget(state.Request)
			return pi.VisionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, err
		},
		Project: func(budget pi.VisionBudget) {
			*canonical, _ = projectCloudAgentVisionRequest(*canonical, cloudAgentVisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, state.DeliveredImageSHAs, state.DeliveredImageComparisons)
		},
		Resolve: func() error {
			var err error
			refs, err = s.cloudAgentAuthorizedImageReferences(run.UserID, state.Request, canonical, authorized)
			return err
		},
	})
	return refs, err
}

func piHasUnboundImage(keys []string, authorized map[string]bool) bool {
	return pi.HasUnboundImage(keys, authorized)
}

type piHistoricalImage struct {
	key     string
	caption string
}

func (s *Host) piHistoricalCanvasImages(run *model.CloudAgentExecution) (map[piHistoricalImage]bool, error) {
	session, entries, err := s.repo.CloudAgentPiSession(run.UserID, run.ConversationID)
	if err != nil {
		return nil, err
	}
	if session.AgentConversationBinding != run.AgentConversationBinding || session.CanvasID != run.CanvasID {
		return nil, kernel.BadAuthRequest("Pi 会话与当前业务范围不一致")
	}
	branch, err := cloudAgentPiActiveBranch(entries, session.ActiveLeafID)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]string, len(entries))
	for _, entry := range entries {
		owners[entry.EntryID] = entry.RunID
	}
	values, err := pi.HistoricalCanvasImages(branch, owners, run.ID)
	if err != nil {
		return nil, err
	}
	historical := make(map[piHistoricalImage]bool, len(values))
	for image, value := range values {
		historical[piHistoricalImage{key: image.Key, caption: image.Caption}] = value
	}
	return historical, nil
}

func projectUnboundPiHistoricalImages(canonical canonicalAgentRequest, historical map[piHistoricalImage]bool, authorized map[string]bool) (canonicalAgentRequest, error) {
	values := make(map[vision.HistoricalImage]bool, len(historical))
	for image, value := range historical {
		values[vision.HistoricalImage{Key: image.key, Caption: image.caption}] = value
	}
	projected, err := vision.ProjectHistoricalMessages(mediaJSON(canonical.Messages), values, authorized)
	if err != nil {
		return canonical, err
	}
	canonical.Messages, err = vision.ApplyProjection(canonical.Messages, projected, piVisionTranscriptHost())
	return canonical, err
}

func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	projection, err := vision.ProjectMessages(mediaJSON(canonical.Messages), vision.Budget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, delivered...)
	images := mediaDecode[[]cloudAgentImageInspection](projection.Inspections, err)
	canonical.Messages = applyCloudAgentVisionProjection(canonical.Messages, projection, nil)
	return canonical, images
}

// piVisionTranscriptHost keeps the host's concrete message values intact while
// vision owns only the positional projection rules.
func piVisionTranscriptHost() vision.TranscriptHost[map[string]any] {
	return vision.TranscriptHost[map[string]any]{
		Clone: func(message map[string]any) map[string]any {
			clone := make(map[string]any, len(message))
			for key, value := range message {
				clone[key] = value
			}
			if parts, ok := message["content"].([]any); ok {
				clone["content"] = append([]any(nil), parts...)
			}
			return clone
		},
		PartCount: func(message map[string]any) int {
			parts, _ := message["content"].([]any)
			return len(parts)
		},
		ReplacePart: func(message map[string]any, index int, content json.RawMessage) (map[string]any, error) {
			parts, ok := message["content"].([]any)
			if !ok || index < 0 || index >= len(parts) {
				return nil, fmt.Errorf("vision part index %d is not a content part", index)
			}
			var part map[string]any
			if err := logicalmodel.DecodeStateJSON(content, &part); err != nil {
				return nil, err
			}
			parts[index] = part
			return message, nil
		},
		DecodeMessage: func(raw json.RawMessage) (map[string]any, error) {
			var message map[string]any
			err := logicalmodel.DecodeStateJSON(raw, &message)
			return message, err
		},
	}
}

// Decode only newly generated values; retain concrete types in the source transcript.
func applyCloudAgentVisionProjection(messages []map[string]any, projection vision.MessageProjection, err error) []map[string]any {
	if err != nil {
		panic(err)
	}
	next, err := vision.ApplyProjection(messages, projection, piVisionTranscriptHost())
	if err != nil {
		panic(err)
	}
	return next
}
