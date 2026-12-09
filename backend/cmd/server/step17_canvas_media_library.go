package main

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17CanvasMediaLibrary struct {
	repo       *repository.Repository
	documents  func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	characters step17CanvasMediaCharacter
}
type step17CanvasMediaCharacter struct {
	step17MediaCharacterHost
	writers func(*repository.Repository) (*projectapp.Runtime, error)
}

func newStep17CanvasMediaLibrary(repo *repository.Repository, svc *service.Service) (runops.MediaLibrary, error) {
	if repo == nil || svc == nil || svc.AgentCanvasDocumentPortForStore == nil || svc.ProjectWriterForStore == nil {
		return nil, runops.ErrUnavailable
	}
	return &step17CanvasMediaLibrary{repo: repo, documents: svc.AgentCanvasDocumentPortForStore, characters: step17CanvasMediaCharacter{writers: svc.ProjectWriterForStore}}, nil
}
func (h step17CanvasMediaCharacter) Create(tx *repository.Repository, userID string, input projectagent.CreateRequest) (projectagent.Created, error) {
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
func (h *step17CanvasMediaLibrary) ResolveCharacter(userID string, node json.RawMessage) (*projectagent.Character, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	return canvasruntime.ResolveMediaCharacter(h.repo, userID, node, h.characters)
}
func (h *step17CanvasMediaLibrary) CharacterReference(userID, nodeID, kind string, character *projectagent.Character) (json.RawMessage, error) {
	if h == nil || h.repo == nil || character == nil {
		return nil, runops.ErrUnavailable
	}
	if kind == "audio" {
		return projectagent.AudioReference(h.repo, userID, nodeID, character)
	}
	return projectagent.ImageReference(h.repo, userID, nodeID, character)
}
func (h *step17CanvasMediaLibrary) Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	if h == nil || h.repo == nil {
		return nil, "", runops.ErrUnavailable
	}
	return canvasruntime.MediaReference(h.repo, userID, projectID, node, h.characters)
}
func (h *step17CanvasMediaLibrary) PrepareCharacter(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	return canvasruntime.PrepareMediaCharacterCreate(h.repo, userID, canvasID, call, h.characters)
}
func (h *step17CanvasMediaLibrary) CreateCharacter(userID, canvasID string, call canvasruntime.Call) (runops.MediaLibraryWrite, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() {
		return runops.MediaLibraryWrite{}, runops.ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	raw, err := canvasruntime.ApplyMediaCharacterCreate(h.repo, userID, canvasID, call, h, h.characters, h.record(&events))
	return runops.MediaLibraryWrite{Result: raw, Mutations: events}, err
}
func (h *step17CanvasMediaLibrary) ListAssets(userID string, scope canvasruntime.MediaAssetScope, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	return canvasruntime.ListMediaScopedAssets(h.repo, userID, scope, call)
}
func (h *step17CanvasMediaLibrary) PrepareAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (runops.MediaLibraryPreview, error) {
	if h == nil || h.repo == nil {
		return runops.MediaLibraryPreview{}, runops.ErrUnavailable
	}
	plan, err := canvasruntime.PrepareMediaAssetBinding(h.repo, userID, canvasID, call, isolated)
	if err != nil {
		return runops.MediaLibraryPreview{}, err
	}
	return runops.MediaLibraryPreview{Canvas: plan.Canvas, Document: plan.Document, BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}
func (h *step17CanvasMediaLibrary) BindAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (runops.MediaLibraryWrite, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() {
		return runops.MediaLibraryWrite{}, runops.ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	raw, err := canvasruntime.ApplyMediaAssetBinding(h.repo, userID, canvasID, call, h, h.record(&events), isolated)
	return runops.MediaLibraryWrite{Result: raw, Mutations: events}, err
}
func (h *step17CanvasMediaLibrary) record(events *[]canvasruntime.Mutation) canvasruntime.MutationRecorder {
	return func(tx *repository.Repository, event canvasruntime.Mutation) error {
		if tx == nil || !tx.InTransaction() {
			return runops.ErrUnavailable
		}
		*events = append(*events, event)
		return nil
	}
}
func (h *step17CanvasMediaLibrary) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if h == nil || tx == nil || row == nil || h.documents == nil {
		return runops.ErrUnavailable
	}
	port, err := h.documents(tx)
	if err != nil {
		return err
	}
	if step17MediaNil(port) {
		return runops.ErrUnavailable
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

var _ runops.MediaLibrary = (*step17CanvasMediaLibrary)(nil)
var _ canvasruntime.DocumentWriter = (*step17CanvasMediaLibrary)(nil)
var _ projectagent.Host = step17CanvasMediaCharacter{}
