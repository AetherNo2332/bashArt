package handler

import (
	"encoding/json"
	"reflect"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func decodeHandlerCanvasDoc(t *testing.T, raw string) map[string]any {
	t.Helper()
	if raw == "" {
		raw = "{}"
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode handler canvas json: %v", err)
	}
	return doc
}

func seedHandlerCanvasDoc(t *testing.T, db *gorm.DB, project *model.CanvasProject, raw string) {
	t.Helper()
	wantRevision := project.Revision
	doc := decodeHandlerCanvasDoc(t, raw)
	repo := repository.New(db)
	seed := *project
	seed.Revision = 0
	if err := repo.UpsertCanvasDocument(&seed, doc); err != nil {
		t.Fatal(err)
	}
	for seed.Revision < wantRevision {
		if err := repo.UpsertCanvasDocument(&seed, doc); err != nil {
			t.Fatal(err)
		}
	}
	reloaded, err := repo.CanvasProjectForUser(seed.UserID, seed.ID)
	if err != nil {
		t.Fatal(err)
	}
	*project = *reloaded
}

func updateHandlerCanvasDoc(t *testing.T, db *gorm.DB, project *model.CanvasProject, raw string) {
	t.Helper()
	repo := repository.New(db)
	if err := repo.UpsertCanvasDocument(project, decodeHandlerCanvasDoc(t, raw)); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.CanvasProjectForUser(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	*project = *reloaded
}

func mustHandlerCanvasJSON(t *testing.T, db *gorm.DB, project *model.CanvasProject) string {
	t.Helper()
	raw, err := repository.New(db).CanvasDocumentJSON(project)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func handlerCanvasDocsEqual(t *testing.T, leftRaw, rightRaw string) bool {
	t.Helper()
	return reflect.DeepEqual(decodeHandlerCanvasDoc(t, leftRaw), decodeHandlerCanvasDoc(t, rightRaw))
}
