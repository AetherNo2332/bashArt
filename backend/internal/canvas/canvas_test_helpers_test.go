package canvas

import (
	"encoding/json"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func migrateCanvasServiceTestTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&model.CanvasEditLease{}, &model.CanvasProject{}, &model.CanvasSnapshot{}, &model.CanvasSnapshotResource{},
		&model.CanvasMutationReceipt{}, &model.CanvasShare{}, &model.CanvasUnitLink{}, &model.Task{},
		&model.CloudAgentExecution{}, &model.Resource{}, &model.Asset{},
		&model.CanvasDocumentEpoch{}, &model.CanvasEntity{}, &model.CanvasField{},
		&model.CanvasEntityVersion{}, &model.CanvasCommandReceipt{}, &model.CanvasCommandEvent{},
		&model.CanvasActorHistory{}, &model.CanvasCommandResource{}, &model.CanvasCreateReceipt{},
	); err != nil {
		t.Fatal(err)
	}
}

func decodeCanvasServiceTestDoc(t *testing.T, raw string) map[string]any {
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

func seedCanvasServiceTestDoc(t *testing.T, repo *repository.Repository, project *model.CanvasProject, raw string) {
	t.Helper()
	wantRevision := project.Revision
	doc := decodeCanvasServiceTestDoc(t, raw)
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
	*project = seed
}

func mustCanvasServiceTestJSON(t *testing.T, repo *repository.Repository, project *model.CanvasProject) string {
	t.Helper()
	raw, err := repo.CanvasDocumentJSON(project)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
