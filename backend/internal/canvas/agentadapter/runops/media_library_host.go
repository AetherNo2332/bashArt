package runops

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

type mediaLibraryHost struct {
	repo       *repository.Repository
	documents  func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	characters mediaLibraryCharacter
}

type mediaLibraryCharacter struct {
	projectagent.Host
	writers func(*repository.Repository) (*projectapp.Runtime, error)
}

func NewMediaLibraryHost(repo *repository.Repository, documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error), writers func(*repository.Repository) (*projectapp.Runtime, error), character projectagent.Host) (MediaLibrary, error) {
	if repo == nil || documents == nil || writers == nil || missing(character) {
		return nil, ErrUnavailable
	}
	return &mediaLibraryHost{repo: repo, documents: documents, characters: mediaLibraryCharacter{Host: character, writers: writers}}, nil
}

func (h mediaLibraryCharacter) Create(tx *repository.Repository, userID string, input projectagent.CreateRequest) (projectagent.Created, error) {
	if tx == nil || h.writers == nil {
		return projectagent.Created{}, projectapp.ErrUnavailable
	}
	writer, err := h.writers(tx)
	if err != nil {
		return projectagent.Created{}, err
	}
	if writer == nil {
		return projectagent.Created{}, projectapp.ErrUnavailable
	}
	req := projectapp.CreateCharacterRequest{Name: input.Name, Definition: input.Definition, AudioResourceID: input.AudioResourceID, VoiceName: input.VoiceName}
	if input.Representations != nil {
		req.Representations = make([]projectapp.CharacterRepresentationInput, len(input.Representations))
	}
	for i, item := range input.Representations {
		req.Representations[i] = projectapp.CharacterRepresentationInput{Role: item.Role, ResourceID: item.ResourceID, Metadata: item.Metadata}
	}
	created, err := writer.CreateCharacter(userID, req)
	if err != nil {
		return projectagent.Created{}, err
	}
	raw, err := json.Marshal(created.Character)
	if err != nil {
		return projectagent.Created{}, err
	}
	var card projectagent.CharacterCardSummary
	if err := json.Unmarshal(raw, &card); err != nil {
		return projectagent.Created{}, err
	}
	return projectagent.Created{AssetID: created.Asset.ID, Character: card}, nil
}

func (h *mediaLibraryHost) ResolveCharacter(userID string, node json.RawMessage) (*projectagent.Character, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	return canvasruntime.ResolveMediaCharacter(h.repo, userID, node, h.characters)
}

func (h *mediaLibraryHost) CharacterReference(userID, nodeID, kind string, character *projectagent.Character) (json.RawMessage, error) {
	if h == nil || h.repo == nil || character == nil {
		return nil, ErrUnavailable
	}
	if kind == "audio" {
		return projectagent.AudioReference(h.repo, userID, nodeID, character)
	}
	return projectagent.ImageReference(h.repo, userID, nodeID, character)
}

func (h *mediaLibraryHost) Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	if h == nil || h.repo == nil {
		return nil, "", ErrUnavailable
	}
	return canvasruntime.MediaReference(h.repo, userID, projectID, node, h.characters)
}

func (h *mediaLibraryHost) PrepareCharacter(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	return canvasruntime.PrepareMediaCharacterCreate(h.repo, userID, canvasID, call, h.characters)
}

func (h *mediaLibraryHost) CreateCharacter(userID, canvasID string, call canvasruntime.Call) (MediaLibraryWrite, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() {
		return MediaLibraryWrite{}, ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	raw, err := canvasruntime.ApplyMediaCharacterCreate(h.repo, userID, canvasID, call, h, h.characters, h.record(&events))
	return MediaLibraryWrite{Result: raw, Mutations: events}, err
}

func (h *mediaLibraryHost) ListAssets(userID string, scope canvasruntime.MediaAssetScope, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	return canvasruntime.ListMediaScopedAssets(h.repo, userID, scope, call)
}

func (h *mediaLibraryHost) PrepareAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (MediaLibraryPreview, error) {
	if h == nil || h.repo == nil {
		return MediaLibraryPreview{}, ErrUnavailable
	}
	plan, err := canvasruntime.PrepareMediaAssetBinding(h.repo, userID, canvasID, call, isolated)
	if err != nil {
		return MediaLibraryPreview{}, err
	}
	return MediaLibraryPreview{Canvas: plan.Canvas, Document: plan.Document, BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}

func (h *mediaLibraryHost) BindAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (MediaLibraryWrite, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() {
		return MediaLibraryWrite{}, ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	raw, err := canvasruntime.ApplyMediaAssetBinding(h.repo, userID, canvasID, call, h, h.record(&events), isolated)
	return MediaLibraryWrite{Result: raw, Mutations: events}, err
}

func (h *mediaLibraryHost) record(events *[]canvasruntime.Mutation) canvasruntime.MutationRecorder {
	return func(tx *repository.Repository, event canvasruntime.Mutation) error {
		if tx == nil || !tx.InTransaction() {
			return ErrUnavailable
		}
		*events = append(*events, event)
		return nil
	}
}

func (h *mediaLibraryHost) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if h == nil || tx == nil || row == nil || h.documents == nil {
		return ErrUnavailable
	}
	port, err := h.documents(tx)
	if err != nil {
		return err
	}
	if missing(port) {
		return ErrUnavailable
	}
	before, err := port.ReadDocument(context.Background(), row.UserID, row.ID)
	if err != nil {
		return err
	}
	after, err := port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: before.OwnerID, CanvasID: before.CanvasID, ExpectedRevision: row.Revision, Before: before.Document, Desired: raw, ReconcileReferences: true})
	if err == nil {
		row.Revision, row.UpdatedAt = after.Revision, after.UpdatedAt
	}
	return err
}

var _ MediaLibrary = (*mediaLibraryHost)(nil)
var _ canvasruntime.DocumentWriter = (*mediaLibraryHost)(nil)
var _ projectagent.Host = mediaLibraryCharacter{}
