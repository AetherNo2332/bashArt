package runops

import (
	"context"
	"encoding/json"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
)

// SaveCanvasDocument retains the caller's CAS revision and immutable before image.
func SaveCanvasDocument(port canvasapp.AgentDocumentPort, row *model.CanvasProject, before, desired json.RawMessage, reconcile bool) error {
	if missing(port) || row == nil {
		return ErrUnavailable
	}
	if len(before) == 0 {
		snapshot, err := port.ReadDocument(context.Background(), row.UserID, row.ID)
		if err != nil {
			return err
		}
		before = snapshot.Document
	}
	snapshot, err := port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: row.UserID, CanvasID: row.ID, ExpectedRevision: row.Revision, Before: before, Desired: desired, ReconcileReferences: reconcile})
	if err != nil {
		return err
	}
	row.Title, row.ProjectID = snapshot.Title, snapshot.ProjectID
	row.Revision, row.UpdatedAt = snapshot.Revision, snapshot.UpdatedAt
	return nil
}
