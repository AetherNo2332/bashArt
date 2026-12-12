package canvasruntime

import (
	"context"
	"encoding/json"
	"reflect"

	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

// StoryboardDocumentHost owns the storyboard adapter's persistence and
// character projections. It binds one document factory and one character host.
type StoryboardDocumentHost struct {
	Documents  func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	Characters MediaCharacterHost
}

func NewStoryboardDocumentHost(documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error), characters MediaCharacterHost) *StoryboardDocumentHost {
	return &StoryboardDocumentHost{Documents: documents, Characters: characters}
}

func storyboardDocumentMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}

func (h *StoryboardDocumentHost) SaveStoryboardDocument(tx *repository.Repository, canvas *model.CanvasProject, desired json.RawMessage) (json.RawMessage, error) {
	if h == nil || tx == nil || canvas == nil || h.Documents == nil {
		return nil, canvasapp.ErrUnavailable
	}
	port, err := h.Documents(tx)
	if err != nil {
		return nil, err
	}
	if storyboardDocumentMissing(port) {
		return nil, canvasapp.ErrUnavailable
	}
	before, err := port.ReadDocument(context.Background(), canvas.UserID, canvas.ID)
	if err != nil {
		return nil, err
	}
	saved, err := port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: canvas.UserID, CanvasID: canvas.ID, ExpectedRevision: canvas.Revision, Before: before.Document, Desired: desired, ReconcileReferences: true})
	if err != nil {
		return nil, err
	}
	canvas.Title, canvas.ProjectID = saved.Title, saved.ProjectID
	canvas.Revision, canvas.UpdatedAt = saved.Revision, saved.UpdatedAt
	snapshot, err := port.ReadDocument(context.Background(), canvas.UserID, canvas.ID)
	return snapshot.Document, err
}

func (h *StoryboardDocumentHost) ReferenceAvailability(repo *repository.Repository, userID, canvasID, kind string, raw json.RawMessage) (json.RawMessage, error) {
	if h == nil {
		return nil, ErrStoryboardHostUnavailable
	}
	return (ReadProjection{Characters: projectagent.CharacterReadHost{}}).ReferenceAvailability(repo, userID, canvasID, kind, raw)
}

func (h *StoryboardDocumentHost) StoryboardCharacterVersion(repo *repository.Repository, userID string, raw json.RawMessage) (json.RawMessage, error) {
	if h == nil {
		return nil, ErrStoryboardHostUnavailable
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, err
	}
	return h.characterVersion(repo, userID, node)
}

func (h *StoryboardDocumentHost) characterVersion(repo *repository.Repository, userID string, node map[string]any) (json.RawMessage, error) {
	meta, _ := node["metadata"].(map[string]any)
	id, _ := meta["characterAssetId"].(string)
	state := map[string]any{"assetId": id}
	asset, err := repo.UserCharacterAsset(userID, id)
	if repo.IsMissing(err) {
		state["unavailable"] = true
		return json.Marshal(state)
	}
	if err != nil {
		return nil, err
	}
	versionID := asset.PrimaryVersionID
	policy, _ := meta["characterVersionPolicy"].(string)
	if policy == "pinned" {
		versionID, _ = meta["characterVersionId"].(string)
	}
	state["versionId"], state["name"] = versionID, asset.Title
	rawNode, err := json.Marshal(node)
	if err != nil {
		return nil, err
	}
	character, err := ResolveMediaCharacter(repo, userID, rawNode, h.Characters)
	if err != nil {
		if !CloudAgentToolErrorIsBusiness(err) {
			return nil, err
		}
		state["unavailable"], state["issue"] = true, CloudAgentSafeToolError(err)
		return json.Marshal(state)
	}
	state["card"] = character.Card
	if representation := character.ImageRepresentation(); representation != nil {
		resource, err := storyboardagent.ResourceVersion(repo, userID, representation.ResourceID)
		if err != nil {
			return nil, err
		}
		state["imageResource"] = resource
	}
	return json.Marshal(state)
}

var _ StoryboardAdapterHost = (*StoryboardDocumentHost)(nil)
