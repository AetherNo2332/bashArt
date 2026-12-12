package bootstrap

import (
	"context"
	"errors"
	"testing"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// A host bound to an outer checkpoint transaction must neither commit early nor
// emit a durable revision when a later checkpoint/recorder step rolls back.
func TestStep17CanvasDocumentWriteJoinsCheckpointRollback(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	user := &model.User{ID: "canvas-checkpoint-owner", Username: "canvas-checkpoint-owner", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := repo.Create(user); err != nil {
		t.Fatal(err)
	}
	row := &model.CanvasProject{ID: "canvas-checkpoint", UserID: user.ID, Title: "before"}
	if err := repo.UpsertCanvasDocument(row, map[string]any{"title": "before", "nodes": []any{}, "connections": []any{}}); err != nil {
		t.Fatal(err)
	}
	before, err := repo.CanvasProjectForUser(user.ID, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("checkpoint recorder rollback")
	err = repo.Transaction(func(tx *repository.Repository) error {
		host, err := newStep17CanvasHost(tx, svc.ResourceStorageLocker(), svc.ModelRuntimeForStore)
		if err != nil {
			return err
		}
		canvas, raw, err := canvasapp.ReadAgentDocument(context.Background(), host, user.ID, row.ID)
		if err != nil {
			return err
		}
		_, err = canvasapp.SaveAgentDocumentHistory(context.Background(), host, canvas, raw,
			[]byte(`{"title":"after","nodes":[],"connections":[]}`))
		if err != nil {
			return err
		}
		stored, err := tx.CanvasProjectForUser(user.ID, row.ID)
		if err != nil {
			return err
		}
		if stored.Title != "after" || stored.Revision <= before.Revision {
			t.Fatalf("transaction write did not persist: %+v", stored)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	after, err := repo.CanvasProjectForUser(user.ID, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Title != before.Title || after.Revision != before.Revision {
		t.Fatalf("canvas escaped checkpoint rollback: before=%+v after=%+v", before, after)
	}
}
