package application

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/model"
)

// ReadAgentDocument preserves the exact port snapshot for legacy caller adapters.
func ReadAgentDocument(ctx context.Context, port AgentDocumentPort, ownerID, canvasID string) (*model.CanvasProject, json.RawMessage, error) {
	if missing(port) || ctx == nil {
		return nil, nil, ErrUnavailable
	}
	snapshot, err := port.ReadDocument(ctx, ownerID, canvasID)
	if err != nil {
		return nil, nil, err
	}
	row := &model.CanvasProject{ID: snapshot.CanvasID, UserID: snapshot.OwnerID,
		Title: snapshot.Title, ProjectID: snapshot.ProjectID, Revision: snapshot.Revision,
		CreatedAt: snapshot.CreatedAt, UpdatedAt: snapshot.UpdatedAt}
	return row, snapshot.Document, nil
}

// SaveAgentDocument runs reference and quota rules in the transaction-bound host.
// The returned document includes reconciled references and authoritative metadata.
func SaveAgentDocument(ctx context.Context, port AgentDocumentPort, row *model.CanvasProject, desired json.RawMessage) (json.RawMessage, error) {
	return saveAgentDocument(ctx, port, row, nil, desired, true)
}

func SaveAgentDocumentHistory(ctx context.Context, port AgentDocumentPort, row *model.CanvasProject, before, desired json.RawMessage) (json.RawMessage, error) {
	return saveAgentDocument(ctx, port, row, before, desired, false)
}

func saveAgentDocument(ctx context.Context, port AgentDocumentPort, row *model.CanvasProject, before, desired json.RawMessage, reconcile bool) (json.RawMessage, error) {
	if missing(port) || row == nil || ctx == nil {
		return nil, ErrUnavailable
	}
	result, err := port.SaveDocument(ctx, AgentDocumentWrite{OwnerID: row.UserID, CanvasID: row.ID,
		ExpectedRevision: row.Revision, Before: before, Desired: desired, ReconcileReferences: reconcile})
	if err != nil {
		return nil, err
	}
	row.Title, row.ProjectID = result.Title, result.ProjectID
	row.Revision, row.UpdatedAt = result.Revision, result.UpdatedAt
	return result.Document, nil
}
