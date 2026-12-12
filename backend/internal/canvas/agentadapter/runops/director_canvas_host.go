package runops

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type directorCanvasHost struct {
	repo              *repository.Repository
	rules             *canvasruntime.DirectorRules
	documents         canvasapp.AgentDocumentPort
	documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
}

type directorCanvasCharacter struct {
	host canvasruntime.MediaCharacterHost
}

func (c directorCanvasCharacter) CharacterVersion(tx *repository.Repository, userID string, node json.RawMessage) (string, error) {
	character, err := canvasruntime.ResolveMediaCharacter(tx, userID, node, c.host)
	if err != nil {
		return "", err
	}
	return character.Card.VersionID, nil
}

func NewDirectorCanvas(tx *repository.Repository, documents canvasapp.AgentDocumentPort, documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error), character canvasruntime.MediaCharacterHost) (DirectorCanvas, error) {
	if tx == nil || missing(documents) || documentsForStore == nil || missing(character) {
		return nil, ErrUnavailable
	}
	rules, err := canvasruntime.NewDirectorRules(directorCanvasCharacter{host: character})
	if err != nil {
		return nil, err
	}
	return &directorCanvasHost{tx, rules, documents, documentsForStore}, nil
}

func (h *directorCanvasHost) Read(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, ErrUnavailable
	}
	return h.rules.Read(h.repo, userID, canvasID, call)
}

func (h *directorCanvasHost) Plan(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, ErrUnavailable
	}
	return h.rules.PrepareMutation(h.repo, userID, canvasID, runID, call)
}

func (h *directorCanvasHost) Apply(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, json.RawMessage, []canvasruntime.Mutation, error) {
	if h == nil || h.repo == nil || h.rules == nil || missing(h.documents) {
		return nil, nil, nil, ErrUnavailable
	}
	events := []canvasruntime.Mutation{}
	plan, raw, err := h.rules.ApplyMutation(h.repo, userID, canvasID, runID, call, h, func(tx *repository.Repository, m canvasruntime.Mutation) error {
		if tx == nil || !tx.InTransaction() {
			return ErrUnavailable
		}
		events = append(events, m)
		return nil
	})
	return plan, raw, events, err
}

func (h *directorCanvasHost) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if h == nil || tx == nil || row == nil || h.documentsForStore == nil {
		return ErrUnavailable
	}
	documents, err := h.documentsForStore(tx)
	if err != nil {
		return err
	}
	if missing(documents) {
		return ErrUnavailable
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

type directorCanvasPreviewReader struct {
	host             *directorCanvasHost
	userID, canvasID string
}

func (h directorCanvasPreviewReader) Document() (json.RawMessage, error) {
	_, doc, err := previsagent.Canvas(h.host.repo, h.userID, h.canvasID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}

func (h directorCanvasPreviewReader) Preview(call canvasruntime.Call) (json.RawMessage, error) {
	return h.host.rules.Preview(h.host.repo, h.userID, h.canvasID, call)
}

func (h *directorCanvasHost) Preview(userID, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, ErrUnavailable
	}
	return PrepareDirectorPreview(directorCanvasPreviewReader{h, userID, canvasID}, canvasID, call)
}

var _ DirectorCanvas = (*directorCanvasHost)(nil)
var _ canvasruntime.DocumentWriter = (*directorCanvasHost)(nil)
