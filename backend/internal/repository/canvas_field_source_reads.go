package repository

import (
	"encoding/json"
	"errors"
	"maps"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// CanvasDocumentForProject returns the document map from S1 field rows in the active epoch.
func (r *Repository) CanvasDocumentForProject(project *model.CanvasProject) (map[string]any, *model.CanvasDocumentEpoch, error) {
	if project == nil {
		return nil, nil, gorm.ErrRecordNotFound
	}
	var epoch *model.CanvasDocumentEpoch
	hasEpochTable := r.db.Migrator().HasTable(&model.CanvasDocumentEpoch{})
	hasFieldTables := r.db.Migrator().HasTable(&model.CanvasEntity{}) && r.db.Migrator().HasTable(&model.CanvasField{})
	if hasEpochTable {
		row, err := r.CommandEpoch(project.UserID, project.ID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, err
		}
		if err == nil {
			epoch = row
		}
	}
	if epoch != nil && hasFieldTables {
		entities, err := r.CanvasEntities(project.ID, epoch.Epoch)
		if err != nil {
			return nil, nil, err
		}
		fields, err := r.ActiveCanvasFields(project.ID, epoch.Epoch)
		if err != nil {
			return nil, nil, err
		}
		if len(fields) > 0 || len(entities) > 0 {
			doc, err := r.AssembleCanvasDocument(project.ID, epoch.Epoch)
			return doc, epoch, err
		}
	}
	return map[string]any{"nodes": []any{}, "connections": []any{}}, epoch, nil
}

// CanvasDocumentMap loads canvas metadata, active epoch and assembled document map for userID/canvasID.
func (r *Repository) CanvasDocumentMap(userID, canvasID string) (*model.CanvasProject, *model.CanvasDocumentEpoch, map[string]any, error) {
	project, err := r.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, nil, nil, err
	}
	doc, epoch, err := r.CanvasDocumentForProject(project)
	if err != nil {
		return nil, nil, nil, err
	}
	return project, epoch, doc, nil
}

// AssembleCanvasDocumentWithRow overlays authoritative canvas row metadata onto a document map.
func AssembleCanvasDocumentWithRow(project model.CanvasProject, doc map[string]any) (json.RawMessage, error) {
	if doc == nil {
		return nil, gorm.ErrInvalidData
	}
	merged := maps.Clone(doc)
	merged["id"] = project.ID
	merged["title"] = project.Title
	merged["projectId"] = project.ProjectID
	merged["revision"] = project.Revision
	merged["createdAt"] = project.CreatedAt
	merged["updatedAt"] = project.UpdatedAt
	return json.Marshal(merged)
}

// CanvasDocumentJSON returns the canonical document JSON for project with authoritative row metadata.
func (r *Repository) CanvasDocumentJSON(project *model.CanvasProject) (json.RawMessage, error) {
	doc, _, err := r.CanvasDocumentForProject(project)
	if err != nil {
		return nil, err
	}
	return AssembleCanvasDocumentWithRow(*project, doc)
}
