package bootstrap

import (
	"encoding/json"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func decodeAppCanvasTestDoc(t *testing.T, raw string) map[string]any {
	t.Helper()
	if raw == "" {
		raw = "{}"
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode app canvas json: %v", err)
	}
	return doc
}

func seedAppCanvasDoc(t *testing.T, db *gorm.DB, project *model.CanvasProject, raw string) {
	t.Helper()
	wantRevision := project.Revision
	doc := decodeAppCanvasTestDoc(t, raw)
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

func updateAppCanvasDoc(t *testing.T, db *gorm.DB, project *model.CanvasProject, raw string) {
	t.Helper()
	repo := repository.New(db)
	if err := repo.UpsertCanvasDocument(project, decodeAppCanvasTestDoc(t, raw)); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.CanvasProjectForUser(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	*project = *reloaded
}

func mustAppCanvasJSON(t *testing.T, repo *repository.Repository, project *model.CanvasProject) string {
	t.Helper()
	raw, err := repo.CanvasDocumentJSON(project)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
