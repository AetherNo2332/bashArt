package main

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/commands"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type step17MediaStoryboard struct {
	repo      *repository.Repository
	svc       *service.Service
	documents mediaflow.DocumentStore
}

func (h *step17MediaStoryboard) ResolveArguments(run mediaflow.Run, call mediaflow.Call, a mediaflow.Args) (mediaflow.Args, error) {
	if a.StoryboardNodeID == "" && a.StoryboardRowID == "" {
		return a, nil
	}
	if err := h.documents.AuthorizeVersionRead(run); err != nil {
		return a, err
	}
	doc, err := h.documents.ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return a, err
	}
	return mediaflow.ResolveStoryboardRunArguments(doc.Raw, run, call, a)
}
func (h *step17MediaStoryboard) ComposePrompt(prompt string, bindings, refs json.RawMessage) (string, error) {
	return mediaflow.ComposeStoryboardPrompt(prompt, bindings, refs)
}
func (h *step17MediaStoryboard) BindOutput(tx mediaflow.Transaction, userID, canvasID string, doc json.RawMessage, a mediaflow.Args, task *model.Task) (json.RawMessage, error) {
	bound, ok := tx.(*step17MediaTransaction)
	if !ok || bound == nil {
		return nil, mediaflow.ErrUnavailable
	}
	epoch, err := bound.repo.CommandEpoch(userID, canvasID)
	if err != nil && !bound.repo.IsMissing(err) {
		return nil, err
	}
	if err == nil {
		active, err := bound.repo.ActiveCanvasTaskBindings(userID, canvasID, epoch.Epoch)
		if err != nil {
			return nil, err
		}
		for _, b := range active {
			if task != nil && b.TaskID == task.ID {
				continue
			}
			var c tasks.Consumer
			_ = json.Unmarshal([]byte(b.ConsumerJSON), &c)
			if b.TargetNodeID == a.StoryboardNodeID && c.RowID == a.StoryboardRowID {
				return nil, cpapp.CreationConflict("该分镜行已有活动任务")
			}
		}
	}
	taskID, status := "", ""
	if task != nil {
		taskID, status = task.ID, string(task.Status)
	}
	return mediaflow.BindStoryboardOutput(doc, a, taskID, status)
}
func (h *step17MediaStoryboard) Materialize(task *model.Task) error {
	if h == nil || h.repo == nil || h.svc == nil || task == nil {
		return mediaflow.ErrUnavailable
	}
	binding, err := h.repo.CanvasTaskBinding(task.ID)
	if h.repo.IsMissing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if binding.OwnerID != task.UserID {
		return kernel.BadAuthRequest("任务画布归属不一致")
	}
	if _, err := h.repo.CanvasProjectForUser(task.UserID, binding.CanvasID); err != nil {
		if h.repo.IsMissing(err) {
			return nil
		}
		return err
	}
	if err := h.repo.EnqueueCanvasMaterialization(task.ID); err != nil {
		return err
	}
	_, runtime := h.svc.CanvasCommandServices()
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	err = runtime.Materialize(context.Background(), task.ID)
	var output *commands.Error
	if errors.As(err, &output) && output.Reason == "result_resource_unavailable" {
		return nil
	}
	return err
}

var _ mediaflow.StoryboardPort = (*step17MediaStoryboard)(nil)
