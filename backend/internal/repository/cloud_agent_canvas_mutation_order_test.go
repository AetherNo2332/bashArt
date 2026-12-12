package repository

import (
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func newMutationOrderRepository(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.CloudAgentCanvasMutation{}); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func mutationOrderRecord(id string, createdAt time.Time) *model.CloudAgentCanvasMutation {
	return &model.CloudAgentCanvasMutation{
		ID: id, RunID: "run", UserID: "user", CanvasID: "canvas", StepID: "step-" + id,
		Operation: "canvas_apply_ops", BeforeRevision: 1, AfterRevision: 2,
		Status: "applied", CreatedAt: createdAt,
	}
}

// The audit chain keeps write order even when two mutations share a timestamp:
// equal times must fall back to insertion order, never to the random ID.
func TestCloudAgentCanvasMutationChainOrderSurvivesEqualTimestamps(t *testing.T) {
	repo := newMutationOrderRepository(t)
	at := time.Now().UTC()
	older := mutationOrderRecord("zzz-older", at)
	newer := mutationOrderRecord("aaa-newer", at)
	for _, mutation := range []*model.CloudAgentCanvasMutation{older, newer} {
		if err := repo.CreateCloudAgentCanvasMutation(mutation); err != nil {
			t.Fatal(err)
		}
	}
	chain, err := repo.CloudAgentCanvasMutationChain("user", "run", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 2 || chain[0].ID != older.ID || chain[1].ID != newer.ID {
		t.Fatalf("audit chain order = %+v, want [%s %s]", chain, older.ID, newer.ID)
	}
	if !chain[1].CreatedAt.After(chain[0].CreatedAt) {
		t.Fatalf("equal timestamps were not made monotonic: %+v", chain)
	}
}
