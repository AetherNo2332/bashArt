package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasDirectorCanvas struct {
	repo              *repository.Repository
	rules             *canvasruntime.DirectorRules
	documents         canvasapp.AgentDocumentPort
	documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
}
type step17CanvasDirectorCharacter struct{}

func (step17CanvasDirectorCharacter) CharacterVersion(tx *repository.Repository, userID string, node json.RawMessage) (string, error) {
	character, err := canvasruntime.ResolveMediaCharacter(tx, userID, node, step17MediaCharacterHost{})
	if err != nil {
		return "", err
	}
	return character.Card.VersionID, nil
}
func newStep17CanvasDirectorCanvas(tx *repository.Repository, documents canvasapp.AgentDocumentPort, documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)) (runops.DirectorCanvas, error) {
	if tx == nil || step17MediaNil(documents) || documentsForStore == nil {
		return nil, runops.ErrUnavailable
	}
	rules, err := canvasruntime.NewDirectorRules(step17CanvasDirectorCharacter{})
	if err != nil {
		return nil, err
	}
	return &step17CanvasDirectorCanvas{tx, rules, documents, documentsForStore}, nil
}
func (h *step17CanvasDirectorCanvas) Read(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return h.rules.Read(h.repo, userID, canvasID, call)
}
func (h *step17CanvasDirectorCanvas) Plan(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return h.rules.PrepareMutation(h.repo, userID, canvasID, runID, call)
}
func (h *step17CanvasDirectorCanvas) Apply(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, json.RawMessage, []canvasruntime.Mutation, error) {
	if h == nil || h.repo == nil || h.rules == nil || step17MediaNil(h.documents) {
		return nil, nil, nil, runops.ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	plan, raw, err := h.rules.ApplyMutation(h.repo, userID, canvasID, runID, call, h, func(tx *repository.Repository, m canvasruntime.Mutation) error {
		if tx == nil || !tx.InTransaction() {
			return runops.ErrUnavailable
		}
		events = append(events, m)
		return nil
	})
	return plan, raw, events, err
}
func (h *step17CanvasDirectorCanvas) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if h == nil || tx == nil || row == nil || h.documentsForStore == nil {
		return runops.ErrUnavailable
	}
	documents, err := h.documentsForStore(tx)
	if err != nil {
		return err
	}
	if step17MediaNil(documents) {
		return runops.ErrUnavailable
	}
	before, err := documents.ReadDocument(context.Background(), row.UserID, row.ID)
	if err != nil {
		return err
	}
	saved, err := documents.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: row.UserID, CanvasID: row.ID, ExpectedRevision: row.Revision, Before: before.Document, Desired: raw, ReconcileReferences: true})
	if err != nil {
		return err
	}
	row.Revision, row.UpdatedAt = saved.Revision, saved.UpdatedAt
	row.Title, row.ProjectID = saved.Title, saved.ProjectID
	return nil
}

type step17CanvasDirectorPreviewReader struct {
	host             *step17CanvasDirectorCanvas
	userID, canvasID string
}

func (h step17CanvasDirectorPreviewReader) Document() (json.RawMessage, error) {
	_, doc, err := previsagent.Canvas(h.host.repo, h.userID, h.canvasID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
func (h step17CanvasDirectorPreviewReader) Preview(call canvasruntime.Call) (json.RawMessage, error) {
	return h.host.rules.Preview(h.host.repo, h.userID, h.canvasID, call)
}
func (h *step17CanvasDirectorCanvas) Preview(userID, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return runops.PrepareDirectorPreview(step17CanvasDirectorPreviewReader{h, userID, canvasID}, canvasID, call)
}

var _ runops.DirectorCanvas = (*step17CanvasDirectorCanvas)(nil)
var _ canvasruntime.DocumentWriter = (*step17CanvasDirectorCanvas)(nil)
