package materializer

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// apply runs inside the canvas command transaction. The result writeback claims
// no extra references: the command already owns the target node, and the
// materialization job is finished in the same transaction as the document write.
func (m *materialization) apply(tx *repository.Repository, doc commands.Document) (commands.Document, map[string]bool, error) {
	next, err := m.applyDocument(tx, doc)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.FinishCanvasMaterialization(m.taskID, m.outcome, m.binding.ResolutionVersion); err != nil {
		return nil, nil, err
	}
	return next, nil, nil
}

func (m *materialization) applyDocument(tx *repository.Repository, doc commands.Document) (commands.Document, error) {
	switch {
	case m.versioned:
		return m.applyMediaVersion(tx, doc)
	case m.binding.Mode == "previs":
		return m.applyPrevis(doc)
	case m.consumer.Kind == "batch" || m.consumer.Kind == "storyboard":
		return m.applyStructuredRow(doc)
	default:
		return m.applyNodeResult(tx, doc)
	}
}

// applyMediaVersion re-reads the binding inside the transaction because the
// projection may have already marked the output ownership as changed.
func (m *materialization) applyMediaVersion(tx *repository.Repository, doc commands.Document) (commands.Document, error) {
	current, err := tx.CanvasTaskBinding(m.taskID)
	if err != nil {
		return nil, err
	}
	base, _, err := mediaversions.BindingBase(current)
	if err != nil {
		return nil, err
	}
	next, outcome, err := settleMediaVersion(tx, doc, *current, base, *m.task, m.outputs, m.consumer)
	m.outcome = outcome
	return next, err
}

// applyPrevis patches the scene that still owns this render task. A scene that
// moved on keeps its current state and the job closes with that reason.
func (m *materialization) applyPrevis(doc commands.Document) (commands.Document, error) {
	var input commands.PrevisRenderInput
	if err := json.Unmarshal([]byte(m.binding.ResultContextJSON), &input); err != nil {
		return nil, err
	}
	scene := commands.PrevisScene(doc, input.SceneID)
	if scene == nil {
		m.outcome = "scene_deleted"
		return doc, nil
	}
	if str(scene["renderTaskId"]) != m.taskID {
		m.outcome = "binding_changed"
		return doc, nil
	}
	scene["renderTaskStatus"] = string(m.task.Status)
	if m.task.Status != model.TaskStatusSucceeded {
		scene["renderError"] = safeError(*m.task)
		return doc, nil
	}
	var result commands.PrevisOutput
	if err := json.Unmarshal([]byte(m.task.ResultJSON), &result); err != nil {
		return nil, err
	}
	updated, reason, err := commands.ApplyPrevisResult(doc, input, m.taskID, result)
	m.outcome = reason
	if err == nil && reason == "applied" {
		for _, output := range m.outputs {
			nodeID := "previs-video-" + m.taskID
			if output.Kind == "image" {
				nodeID = "previs-preview-" + m.taskID
			}
			metadata(findNode(updated, nodeID))["assetId"] = output.AssetID
		}
	}
	return updated, err
}

// applyStructuredRow writes a batch-table or storyboard row result. The row's
// declared output slot and the output's task identity are the same durable claim
// for a failure as for a success.
func (m *materialization) applyStructuredRow(doc commands.Document) (commands.Document, error) {
	node := findNode(doc, m.binding.TargetNodeID)
	if node == nil {
		m.outcome = "target_deleted"
		return doc, nil
	}
	row := consumerRow(node, m.consumer)
	if row == nil {
		m.outcome = "row_deleted"
		return doc, nil
	}
	if str(row["taskId"]) != m.taskID {
		m.outcome = "binding_changed"
		return doc, nil
	}
	expected := m.consumer.OutputNodeID
	field := "outputNodeId"
	if m.consumer.Kind == "storyboard" {
		field = m.consumer.Field
	}
	if m.task.Status == model.TaskStatusSucceeded {
		return m.applyStructuredSuccess(doc, row, expected, field)
	}
	if expected != "" && m.binding.Mode != "text" && str(row[field]) != expected {
		m.outcome = "output_binding_changed"
		return doc, nil
	}
	row["errorDetails"] = safeError(*m.task)
	if output := findNode(doc, expected); output != nil && str(metadata(output)["taskId"]) == m.taskID {
		meta := metadata(output)
		meta["taskStatus"], meta["status"], meta["errorDetails"] = string(m.task.Status), resultStatus(m.task.Status), safeError(*m.task)
	}
	row["taskStatus"], row["status"] = string(m.task.Status), resultStatus(m.task.Status)
	return doc, nil
}

func (m *materialization) applyStructuredSuccess(doc commands.Document, row map[string]any, expected, field string) (commands.Document, error) {
	if len(m.outputs) == 0 {
		return nil, fmt.Errorf("task output missing")
	}
	if m.binding.Mode == "text" {
		data := outputData(m.outputs[0])
		row[m.consumer.Field] = str(data["content"])
	} else {
		result := findNode(doc, expected)
		if result == nil || str(row[field]) != expected || str(metadata(result)["taskId"]) != m.taskID {
			m.outcome = "output_binding_changed"
			return doc, nil
		}
		if err := applyOutput(result, *m.task, m.outputs[0]); err != nil {
			return nil, err
		}
	}
	row["taskStatus"], row["status"] = string(m.task.Status), resultStatus(m.task.Status)
	return doc, nil
}

// applyNodeResult writes a single-node result: batch documents, storyboard
// tables, text and media nodes.
func (m *materialization) applyNodeResult(tx *repository.Repository, doc commands.Document) (commands.Document, error) {
	node := findNode(doc, m.binding.TargetNodeID)
	if node == nil {
		m.outcome = "target_deleted"
		return doc, nil
	}
	meta := metadata(node)
	if str(meta["taskId"]) != m.taskID {
		m.outcome = "binding_changed"
		return doc, nil
	}
	if m.consumer.Kind == "batch_document" && m.task.Status == model.TaskStatusSucceeded {
		return m.applyBatchDocument(doc)
	}
	if m.consumer.Kind == "storyboard_document" {
		next, done, err := m.applyStoryboardDocument(tx, doc, meta)
		if done || err != nil {
			return next, err
		}
	}
	if m.binding.Mode == "text" && str(meta["content"]) != m.binding.OriginalContent {
		m.outcome = "text_edited"
		meta["taskStatus"], meta["status"] = string(m.task.Status), "idle"
		return doc, nil
	}
	if m.task.Status == model.TaskStatusSucceeded {
		if len(m.outputs) == 0 {
			return nil, fmt.Errorf("task output missing")
		}
		if err := applyOutput(node, *m.task, m.outputs[0]); err != nil {
			return nil, err
		}
		selectVersion(doc, node)
	} else {
		meta["taskStatus"], meta["status"], meta["errorDetails"] = string(m.task.Status), resultStatus(m.task.Status), safeError(*m.task)
	}
	return doc, nil
}

// applyBatchDocument rewrites a list-analysis table from the structured result.
func (m *materialization) applyBatchDocument(doc commands.Document) (commands.Document, error) {
	var context commands.BatchDocumentContext
	if err := json.Unmarshal([]byte(m.binding.ResultContextJSON), &context); err != nil {
		return nil, err
	}
	updated, err := commands.ApplyGeneratedBatchDocument(doc, m.taskID, m.task.ResultJSON, context)
	if err != nil {
		return nil, err
	}
	meta := metadata(findNode(updated, m.binding.TargetNodeID))
	meta["taskStatus"], meta["status"], meta["taskProgress"] = "succeeded", "success", 100
	delete(meta, "errorDetails")
	return updated, nil
}

// applyStoryboardDocument replaces the frozen split scope. A locally edited
// storyboard is never overwritten, and an invalid payload is repaired once
// before the row is reported as failed.
func (m *materialization) applyStoryboardDocument(tx *repository.Repository, doc commands.Document, meta map[string]any) (commands.Document, bool, error) {
	current, err := json.Marshal(meta["storyboard"])
	if err != nil {
		return nil, true, err
	}
	if string(current) != m.binding.OriginalContent {
		m.outcome = "storyboard_edited"
		meta["taskStatus"], meta["status"] = string(m.task.Status), "error"
		meta["errorDetails"] = "拆镜期间分镜表被修改，结果未写入；请重新拆镜"
		return doc, true, nil
	}
	if m.task.Status != model.TaskStatusSucceeded {
		return doc, false, nil
	}
	var context commands.StoryboardTaskContext
	if strings.TrimSpace(m.binding.ResultContextJSON) != "" {
		if err := json.Unmarshal([]byte(m.binding.ResultContextJSON), &context); err != nil {
			return nil, true, err
		}
	}
	updated, splitResult, applyErr := commands.ApplyStoryboardSplit(doc, m.binding.TargetNodeID, m.taskID, m.task.ResultJSON, context.Scope)
	if applyErr != nil {
		var validation *commands.Error
		if !errors.As(applyErr, &validation) {
			return nil, true, applyErr
		}
		if repaired, repairErr := commands.RepairStoryboardSplitPayload(m.task.ResultJSON); repairErr == nil {
			updated, splitResult, applyErr = commands.ApplyStoryboardSplit(doc, m.binding.TargetNodeID, m.taskID, repaired, context.Scope)
		}
	}
	if applyErr != nil {
		m.outcome = "storyboard_apply_failed"
		meta["taskStatus"], meta["status"] = string(m.task.Status), "error"
		meta["errorDetails"] = applyErr.Error()
		return doc, true, nil
	}
	context.Result = &splitResult
	encoded, err := json.Marshal(context)
	if err != nil {
		return nil, true, err
	}
	if err := tx.UpdateCanvasTaskBindingResultContext(m.taskID, m.binding.OwnerID, string(encoded)); err != nil {
		return nil, true, err
	}
	meta = metadata(findNode(updated, m.binding.TargetNodeID))
	meta["taskStatus"], meta["status"], meta["taskProgress"] = string(m.task.Status), "success", 100
	delete(meta, "errorDetails")
	return updated, true, nil
}
