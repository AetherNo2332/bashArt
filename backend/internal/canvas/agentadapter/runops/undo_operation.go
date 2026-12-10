package runops

import (
	"encoding/json"
	"strings"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

type UndoRun struct{ CanvasID, Status string }
type UndoCanvas struct {
	Revision int64
	Document json.RawMessage
}

// UndoTransaction is bound to both the run CAS and canvas atomic write. Save,
// marks and Finish must share that transaction and publish no external effects.
type UndoTransaction interface {
	MutationChain() ([]UndoMutation, error)
	Canvas() (UndoCanvas, error)
	Save(UndoCanvas, json.RawMessage) (int64, error)
	MarkUndone([]UndoMutation) error
	Finish(event json.RawMessage) error
}
type UndoOperation interface {
	WithUndoTransaction(userID, runID string, fn func(UndoRun, UndoTransaction) error) error
}

func UndoRunCanvas(operation UndoOperation, userID, runID, reason string) (*UndoResult, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if strings.TrimSpace(runID) == "" {
		return nil, kernel.BadAuthRequest("缺少 Agent 运行 ID")
	}
	if len([]rune(reason)) > 2000 {
		return nil, kernel.BadAuthRequest("撤销理由过长")
	}
	if missing(operation) {
		return nil, ErrUnavailable
	}
	var result *UndoResult
	err := operation.WithUndoTransaction(userID, runID, func(run UndoRun, tx UndoTransaction) error {
		if tx == nil {
			return ErrUnavailable
		}
		if !RunFinished(run.Status) {
			return cpapp.CreationConflict("Agent 仍在运行，结束后才能撤销本次修改")
		}
		chain, err := tx.MutationChain()
		if err != nil {
			return err
		}
		if err = ValidateUndoChain(chain); err != nil {
			return err
		}
		canvas, err := tx.Canvas()
		if err != nil {
			return err
		}
		next, ids, err := UndoDocument(chain, canvas.Document)
		if err != nil {
			return err
		}
		revision, err := tx.Save(canvas, next)
		if err != nil {
			return err
		}
		if err = tx.MarkUndone(chain); err != nil {
			return err
		}
		event, err := json.Marshal(map[string]any{"canvasId": run.CanvasID, "scope": "run", "revision": revision, "restoredNodeIds": ids, "reason": strings.TrimSpace(reason)})
		if err != nil {
			return err
		}
		if err = tx.Finish(event); err != nil {
			return err
		}
		result = &UndoResult{Revision: revision, RestoredNodeIDs: ids}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrUnavailable
	}
	return result, nil
}
