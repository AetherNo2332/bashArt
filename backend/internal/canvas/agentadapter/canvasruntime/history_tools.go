package canvasruntime

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

type HistoryPlan struct{ Preview cloudAgentApprovalPreview }
type cloudAgentHistoryPlan struct {
	canvas     *model.CanvasProject
	mutation   *model.CloudAgentCanvasMutation
	document   map[string]any
	beforeJSON string
	beforeHash string
	Preview    cloudAgentApprovalPreview
}

func prepareCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*cloudAgentHistoryPlan, error) {
	var args struct {
		SnapshotHash string `json:"snapshotHash"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeRaw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	hash := cloudAgentCanvasHash(doc)
	var mutation *model.CloudAgentCanvasMutation
	if call.Function.Name == "canvas_redo" {
		mutation, err = repo.CloudAgentCanvasMutationForRedo(userID, runID, canvasID)
	} else {
		mutation, err = repo.CloudAgentCanvasMutationForUndo(userID, runID, canvasID)
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("当前运行没有可撤销或重做的画布操作")
		}
		return nil, err
	}
	if mutation.CanvasID != canvasID || mutation.HasSubmittedTask {
		return nil, BadAuthRequest("已提交的生成任务不能通过画布历史撤销或重做")
	}
	// Historical content is server-owned. Public tool schemas never require
	// the model to carry these internal conflict checks or recovery snapshots.
	target, expected, status, label := mutation.BeforeJSON, mutation.AfterSnapshotHash, "applied", "撤销"
	if call.Function.Name == "canvas_redo" {
		target, expected, status, label = mutation.AfterJSON, mutation.BeforeSnapshotHash, "undone", "重做"
	}
	if target == "" || mutation.Status != status {
		return nil, BadAuthRequest("当前操作没有可用的" + label + "快照")
	}
	if args.SnapshotHash != hash || hash != expected {
		return nil, cloudAgentSnapshotConflictError("画布发生后续变化，未执行" + label)
	}
	targetDoc, err := creationDocument(target)
	if err != nil {
		return nil, err
	}
	targetHash := mutation.BeforeSnapshotHash
	if call.Function.Name == "canvas_redo" {
		targetHash = mutation.AfterSnapshotHash
	}
	if cloudAgentCanvasHash(targetDoc) != targetHash {
		return nil, BadAuthRequest("画布历史快照无效")
	}
	return &cloudAgentHistoryPlan{canvas: canvas, mutation: mutation, document: targetDoc, beforeJSON: string(beforeRaw), beforeHash: hash, Preview: cloudAgentApprovalPreview{Kind: "canvas_history", Title: label + "画布操作", Description: label + "本次运行的最近一项可恢复画布变更，已提交任务和费用保持原状。", Items: []cloudAgentApprovalPreviewItem{{Operation: call.Function.Name, Summary: label + mutation.Operation}}}}, nil
}
func ApplyHistory(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, writer DocumentWriter, recorder MutationRecorder) (any, error) {
	if recorder == nil {
		return nil, BadAuthRequest("画布历史事件记录宿主缺失")
	}
	var out any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := prepareCloudAgentHistory(tx, userID, canvasID, runID, call)
		if err != nil {
			return err
		}
		if err := saveCanvasRuleDocument(writer, tx, plan.canvas, plan.document); err != nil {
			return err
		}
		if call.Function.Name == "canvas_redo" {
			err = tx.MarkCloudAgentCanvasMutationReapplied(userID, runID, plan.mutation.ID)
		} else {
			err = tx.MarkCloudAgentCanvasMutationUndone(userID, runID, plan.mutation.ID, time.Now().UTC())
		}
		if err != nil {
			return err
		}
		if err := recorder(tx, cloudAgentMutationInput{UserID: userID, CanvasID: canvasID, BeforeJSON: plan.beforeJSON, Operation: call.Function.Name, Preview: &plan.Preview}); err != nil {
			return err
		}
		out = map[string]any{"accepted": true, "canvasId": canvasID, "snapshotHash": cloudAgentCanvasHash(plan.document), "operationId": plan.mutation.ID, "summary": plan.Preview.Description}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func PrepareHistory(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*HistoryPlan, error) {
	plan, err := prepareCloudAgentHistory(repo, userID, canvasID, runID, call)
	if err != nil {
		return nil, err
	}
	return &HistoryPlan{Preview: plan.Preview}, nil
}
