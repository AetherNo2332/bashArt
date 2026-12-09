package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

type cloudAgentHistoryPlan struct {
	Canvas     *model.CanvasProject
	Mutation   *model.CloudAgentCanvasMutation
	Document   map[string]any
	BeforeJSON string
	BeforeHash string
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
			return nil, NotFound("当前运行没有可撤销或重做的画布操作")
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
	return &cloudAgentHistoryPlan{Canvas: canvas, Mutation: mutation, Document: targetDoc, BeforeJSON: string(beforeRaw), BeforeHash: hash, Preview: cloudAgentApprovalPreview{Kind: "canvas_history", Title: label + "画布操作", Description: label + "本次运行的最近一项可恢复画布变更，已提交任务和费用保持原状。", Items: []cloudAgentApprovalPreviewItem{{Operation: call.Function.Name, Summary: label + mutation.Operation}}}}, nil
}
func applyCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, state *cloudAgentRuntime, call cloudAgentCall, policy RuntimePolicySetting) (any, error) {
	var out any
	err := repo.CanvasAtomicWrite(context.Background(), userID, canvasID, func(tx *repository.Repository) error {
		plan, err := prepareCloudAgentHistory(tx, userID, canvasID, runID, call)
		if err != nil {
			return err
		}
		if err := saveCloudAgentDocument(tx, plan.Canvas, plan.Document, policy); err != nil {
			return err
		}
		if call.Function.Name == "canvas_redo" {
			err = tx.MarkCloudAgentCanvasMutationReapplied(userID, runID, plan.Mutation.ID)
		} else {
			err = tx.MarkCloudAgentCanvasMutationUndone(userID, runID, plan.Mutation.ID, time.Now().UTC())
		}
		if err != nil {
			return err
		}
		if err := emitCloudAgentCanvasChange(tx, runID, state, cloudAgentMutationInput{UserID: userID, CanvasID: canvasID, BeforeJSON: plan.BeforeJSON, Operation: call.Function.Name, Preview: &plan.Preview}); err != nil {
			return err
		}
		out = map[string]any{"accepted": true, "canvasId": canvasID, "snapshotHash": cloudAgentCanvasHash(plan.Document), "operationId": plan.Mutation.ID, "summary": plan.Preview.Description}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
