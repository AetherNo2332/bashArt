package commands

import (
	"context"
	"testing"

	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

func TestCommandPersistWritesFieldRowsAndReceiptInverse(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	ctx, p := context.Background(), ownerContext().Principal

	receipt, err := svc.Execute(ctx, p, edit(snap, "a", "updated field content", "op-field-1"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Inverse == nil || len(receipt.Inverse.Entities) == 0 {
		t.Fatalf("expected Receipt.Inverse populated on command write, got %+v", receipt.Inverse)
	}
	var fieldRow model.CanvasField
	if err := db.Where("canvas_id = ? AND epoch = ? AND entity_key = ? AND path = ? AND deleted = ?",
		snap.CanvasID, snap.DocumentEpoch, "node:a", "metadata.content", false).First(&fieldRow).Error; err != nil {
		t.Fatal(err)
	}
	if fieldRow.ValueJSON != `"updated field content"` || fieldRow.CommitRevision != receipt.Revision {
		t.Fatalf("unexpected field row state after command write: %+v", fieldRow)
	}
	var untouched model.CanvasField
	if err := db.Where("canvas_id = ? AND epoch = ? AND entity_key = ? AND path = ? AND deleted = ?",
		snap.CanvasID, snap.DocumentEpoch, "node:b", "id", false).First(&untouched).Error; err != nil {
		t.Fatal(err)
	}
	if untouched.CommitRevision != snap.Revision {
		t.Fatalf("expected untouched sibling entity commit_revision=%d, got %d", snap.Revision, untouched.CommitRevision)
	}
	var orderField model.CanvasField
	if err := db.Where("canvas_id = ? AND epoch = ? AND entity_key = ?",
		snap.CanvasID, snap.DocumentEpoch, fieldsource.NodeOrderEntityKey).First(&orderField).Error; err != nil {
		t.Fatal(err)
	}
}
