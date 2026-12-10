package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasUndo struct {
	repo      *repository.Repository
	storage   sync.Locker
	documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	finish    func(*model.CloudAgentExecution, json.RawMessage) error
}

func newStep17CanvasUndo(repo *repository.Repository, storage sync.Locker, documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error), finish func(*model.CloudAgentExecution, json.RawMessage) error) runops.UndoOperation {
	return &step17CanvasUndo{repo, storage, documents, finish}
}

type step17CanvasUndoTx struct {
	repo     *repository.Repository
	row      *model.CloudAgentExecution
	document canvasapp.AgentDocumentSnapshot
	port     canvasapp.AgentDocumentPort
	finish   func(*model.CloudAgentExecution, json.RawMessage) error
}

func (h *step17CanvasUndo) WithUndoTransaction(userID, runID string, fn func(runops.UndoRun, runops.UndoTransaction) error) error {
	if h == nil {
		return fmt.Errorf("undo operation unavailable: %w", runops.ErrUnavailable)
	}
	if h.repo == nil {
		return fmt.Errorf("undo repository unavailable: %w", runops.ErrUnavailable)
	}
	if step17MediaNil(h.storage) {
		return fmt.Errorf("undo storage lock unavailable: %w", runops.ErrUnavailable)
	}
	if h.documents == nil {
		return fmt.Errorf("undo document factory unavailable: %w", runops.ErrUnavailable)
	}
	if h.finish == nil {
		return fmt.Errorf("undo completion callback unavailable: %w", runops.ErrUnavailable)
	}
	if fn == nil {
		return fmt.Errorf("undo application unavailable: %w", runops.ErrUnavailable)
	}
	h.storage.Lock()
	defer h.storage.Unlock()
	row, err := h.repo.CloudAgent(userID, runID)
	if err != nil {
		if h.repo.IsMissing(err) {
			return kernel.WrapAppError(404, "Agent 运行不存在", err)
		}
		return err
	}
	return h.repo.MutateCloudAgent(userID, runID, row.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		return tx.CanvasAtomicWrite(context.Background(), userID, current.CanvasID, func(bound *repository.Repository) error {
			port, err := h.documents(bound)
			if err != nil {
				return err
			}
			if step17MediaNil(port) {
				return runops.ErrUnavailable
			}
			return fn(runops.UndoRun{CanvasID: current.CanvasID, Status: current.Status}, &step17CanvasUndoTx{repo: bound, row: current, port: port, finish: h.finish})
		})
	})
}
func (tx *step17CanvasUndoTx) MutationChain() ([]runops.UndoMutation, error) {
	rows, err := tx.repo.CloudAgentCanvasMutationChain(tx.row.UserID, tx.row.ID, tx.row.CanvasID)
	if err != nil {
		return nil, err
	}
	result := make([]runops.UndoMutation, 0, len(rows))
	for _, row := range rows {
		result = append(result, runops.UndoMutation{ID: row.ID, Status: row.Status, BeforeJSON: row.BeforeJSON, AfterJSON: row.AfterJSON, HasSubmittedTask: row.HasSubmittedTask})
	}
	return result, nil
}
func (tx *step17CanvasUndoTx) Canvas() (runops.UndoCanvas, error) {
	value, err := tx.port.ReadDocument(context.Background(), tx.row.UserID, tx.row.CanvasID)
	if err != nil {
		return runops.UndoCanvas{}, err
	}
	tx.document = value
	return runops.UndoCanvas{Revision: value.Revision, Document: value.Document}, nil
}
func (tx *step17CanvasUndoTx) Save(before runops.UndoCanvas, next json.RawMessage) (int64, error) {
	row, err := tx.port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: tx.document.OwnerID, CanvasID: tx.document.CanvasID, ExpectedRevision: before.Revision, Before: before.Document, Desired: next})
	if err != nil {
		return 0, step17CanvasUndoSaveError(err)
	}
	tx.document = row
	return row.Revision, nil
}
func (tx *step17CanvasUndoTx) MarkUndone(chain []runops.UndoMutation) error {
	now := time.Now().UTC()
	for index := len(chain) - 1; index >= 0; index-- {
		err := tx.repo.MarkCloudAgentCanvasMutationUndone(tx.row.UserID, tx.row.ID, chain[index].ID, now)
		if errors.Is(err, repository.ErrCreationConflict) {
			mapped := kernel.AgentUndoConflict("本次修改已被处理，请重新读取画布", nil)
			mapped.Cause = err
			return mapped
		}
		if err != nil {
			return err
		}
	}
	return nil
}
func (tx *step17CanvasUndoTx) Finish(event json.RawMessage) error { return tx.finish(tx.row, event) }
func step17CanvasUndoSaveError(err error) error {
	if errors.Is(err, repository.ErrCreationConflict) || errors.Is(err, canvasapp.ErrDocumentConflict) {
		mapped := kernel.AgentUndoConflict("画布刚刚发生了新的修改，请稍后重试撤销", nil)
		mapped.Cause = err
		return mapped
	}
	var lease *repository.CanvasEditLeaseError
	if errors.As(err, &lease) {
		mapped := kernel.AgentUndoConflict("有人正在编辑 Agent 修改过的节点，结束编辑后再撤销", map[string]any{"ids": []string{lease.NodeID}})
		mapped.Cause = err
		return mapped
	}
	return err
}

var _ runops.UndoOperation = (*step17CanvasUndo)(nil)
var _ runops.UndoTransaction = (*step17CanvasUndoTx)(nil)
