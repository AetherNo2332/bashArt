package main

import (
	"context"
	"encoding/json"
	"reflect"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17StoryboardAdapterHost struct{ svc *service.Service }

func newStep17StoryboardAdapter(svc *service.Service) (*storyboardagent.Adapter, error) {
	if svc == nil {
		return nil, canvasruntime.ErrStoryboardHostUnavailable
	}
	return canvasruntime.NewStoryboardAdapter(&step17StoryboardAdapterHost{svc})
}
func rawNode(value any) json.RawMessage     { raw, _ := json.Marshal(value); return raw }
func step17StoryboardText(value any) string { s, _ := value.(string); return s }
func step17StoryboardMetadata(node map[string]any) map[string]any {
	m, _ := node["metadata"].(map[string]any)
	return m
}
func (h *step17StoryboardAdapterHost) SaveStoryboardDocument(tx *repository.Repository, canvas *model.CanvasProject, desired json.RawMessage) (json.RawMessage, error) {
	if h == nil || h.svc == nil || tx == nil || canvas == nil || h.svc.AgentCanvasDocumentPortForStore == nil {
		return nil, canvasapp.ErrUnavailable
	}
	port, err := h.svc.AgentCanvasDocumentPortForStore(tx)
	if err != nil {
		return nil, err
	}
	if port == nil || (reflect.ValueOf(port).Kind() == reflect.Pointer && reflect.ValueOf(port).IsNil()) {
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
func (h *step17StoryboardAdapterHost) ReferenceAvailability(repo *repository.Repository, userID, canvasID, kind string, raw json.RawMessage) (json.RawMessage, error) {
	return (canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}}).ReferenceAvailability(repo, userID, canvasID, kind, raw)
}
func (h *step17StoryboardAdapterHost) StoryboardCharacterVersion(repo *repository.Repository, userID string, raw json.RawMessage) (json.RawMessage, error) {
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, err
	}
	return h.characterVersion(repo, userID, node)
}
func (h *step17StoryboardAdapterHost) characterVersion(repo *repository.Repository, userID string, node map[string]any) (json.RawMessage, error) {
	meta := step17StoryboardMetadata(node)
	id := step17StoryboardText(meta["characterAssetId"])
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
	if step17StoryboardText(meta["characterVersionPolicy"]) == "pinned" {
		versionID = step17StoryboardText(meta["characterVersionId"])
	}
	state["versionId"], state["name"] = versionID, asset.Title
	character, err := canvasruntime.ResolveMediaCharacter(repo, userID, rawNode(node), step17MediaCharacterHost{})
	if err != nil {
		if !canvasruntime.CloudAgentToolErrorIsBusiness(err) {
			return nil, err
		}
		state["unavailable"], state["issue"] = true, canvasruntime.CloudAgentSafeToolError(err)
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
