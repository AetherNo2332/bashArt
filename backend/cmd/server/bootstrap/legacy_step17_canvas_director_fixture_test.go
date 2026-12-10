package bootstrap

import (
	"context"
	"encoding/json"
	"reflect"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Test composition mirrors cmd/server: business rules stay in DirectorRules,
// and every document write uses the caller's transaction-scoped port.
type step17FixtureDirectorCanvas struct {
	repo              *repository.Repository
	rules             *canvasruntime.DirectorRules
	documents         canvasapp.AgentDocumentPort
	documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
}
type step17FixtureDirectorCharacter struct{}

func (step17FixtureDirectorCharacter) CharacterVersion(tx *repository.Repository, userID string, node json.RawMessage) (string, error) {
	character, err := canvasruntime.ResolveMediaCharacter(tx, userID, node, mediaCharacterHost{})
	if err != nil {
		return "", err
	}
	return character.Card.VersionID, nil
}
func newStep17FixtureDirectorCanvas(tx *repository.Repository, documents canvasapp.AgentDocumentPort, documentsForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)) (runops.DirectorCanvas, error) {
	if tx == nil || step17FixtureDirectorNil(documents) || documentsForStore == nil {
		return nil, runops.ErrUnavailable
	}
	rules, err := canvasruntime.NewDirectorRules(step17FixtureDirectorCharacter{})
	if err != nil {
		return nil, err
	}
	return &step17FixtureDirectorCanvas{tx, rules, documents, documentsForStore}, nil
}
func (h *step17FixtureDirectorCanvas) Read(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return h.rules.Read(h.repo, userID, canvasID, call)
}
func (h *step17FixtureDirectorCanvas) Plan(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return h.rules.PrepareMutation(h.repo, userID, canvasID, runID, call)
}
func (h *step17FixtureDirectorCanvas) Apply(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, json.RawMessage, []canvasruntime.Mutation, error) {
	if h == nil || h.repo == nil || h.rules == nil || step17FixtureDirectorNil(h.documents) {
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
func (h *step17FixtureDirectorCanvas) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if h == nil || tx == nil || row == nil || h.documentsForStore == nil {
		return runops.ErrUnavailable
	}
	documents, err := h.documentsForStore(tx)
	if err != nil {
		return err
	}
	if step17FixtureDirectorNil(documents) {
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

type step17FixtureDirectorPreviewReader struct {
	host             *step17FixtureDirectorCanvas
	userID, canvasID string
}

func (h step17FixtureDirectorPreviewReader) Document() (json.RawMessage, error) {
	_, doc, err := previsagent.Canvas(h.host.repo, h.userID, h.canvasID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
func (h step17FixtureDirectorPreviewReader) Preview(call canvasruntime.Call) (json.RawMessage, error) {
	return h.host.rules.Preview(h.host.repo, h.userID, h.canvasID, call)
}
func (h *step17FixtureDirectorCanvas) Preview(userID, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	if h == nil || h.repo == nil || h.rules == nil {
		return nil, runops.ErrUnavailable
	}
	return runops.PrepareDirectorPreview(step17FixtureDirectorPreviewReader{h, userID, canvasID}, canvasID, call)
}

var _ runops.DirectorCanvas = (*step17FixtureDirectorCanvas)(nil)
var _ canvasruntime.DocumentWriter = (*step17FixtureDirectorCanvas)(nil)

func step17FixtureDirectorNil(value any) bool {
	if value == nil {
		return true
	}
	kind := reflect.ValueOf(value)
	switch kind.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return kind.IsNil()
	default:
		return false
	}
}
