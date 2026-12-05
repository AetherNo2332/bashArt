package repository

import (
	"encoding/json"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

func migrateCanvasTruthTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&model.CanvasProject{},
		&model.CanvasDocumentEpoch{},
		&model.CanvasEntity{},
		&model.CanvasField{},
		&model.CanvasEntityVersion{},
		&model.CanvasCommandReceipt{},
		&model.CanvasCommandEvent{},
		&model.CanvasActorHistory{},
		&model.CanvasCommandResource{},
		&model.CanvasCreateReceipt{},
	); err != nil {
		t.Fatal(err)
	}
}

func decodeCanvasTestDoc(t *testing.T, raw string) map[string]any {
	t.Helper()
	if raw == "" {
		raw = "{}"
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode canvas test json: %v", err)
	}
	return doc
}

func seedCanvasTestDoc(t *testing.T, repo *Repository, project *model.CanvasProject, raw string) {
	t.Helper()
	if err := repo.UpsertCanvasDocument(project, decodeCanvasTestDoc(t, raw)); err != nil {
		t.Fatal(err)
	}
}

func mustCanvasTestJSON(t *testing.T, repo *Repository, project *model.CanvasProject) string {
	t.Helper()
	raw, err := repo.CanvasDocumentJSON(project)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func seedCanvasFieldsOnly(t *testing.T, db *gorm.DB, project *model.CanvasProject, raw string) {
	t.Helper()
	if project.Revision <= 0 {
		project.Revision = 1
	}
	now := time.Now().UTC()
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	epoch := model.CanvasDocumentEpoch{
		CanvasID: project.ID, OwnerID: project.UserID, Epoch: "epoch-" + project.ID,
		EventSeq: 1, UpdatedAt: now,
	}
	if err := db.Create(&epoch).Error; err != nil {
		t.Fatal(err)
	}
	entities, fields, err := fieldsource.FlattenDocument(project.ID, epoch.Epoch, decodeCanvasTestDoc(t, raw), project.Revision, "test-seed", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entities) > 0 {
		if err := db.Create(&entities).Error; err != nil {
			t.Fatal(err)
		}
	}
	if len(fields) > 0 {
		if err := db.Create(&fields).Error; err != nil {
			t.Fatal(err)
		}
	}
}
