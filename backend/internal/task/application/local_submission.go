package application

import (
	"context"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// SubmitLocalTask admits an already validated local render/transcription intent.
// It bypasses provider routing and billing, never quota/control/transaction rules.
func (r *Runtime) SubmitLocalTask(ctx context.Context, userID string, intent TaskIntent, a SubmissionAuthority) (*model.Task, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	if ctx == nil {
		return nil, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch intent.Type {
	case model.TaskTypeTimelineRender, model.TaskTypeTimelineTranscription:
	default:
		return nil, kernel.BadAuthRequest("本地任务类型无效")
	}
	if r.effects.Draining() {
		return nil, &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	// Validate the entire wire before persisting; local inputs retain exact bytes.
	if _, err := decodeObject(intent.Input); err != nil {
		return nil, err
	}
	t := &model.Task{ID: r.effects.NewID(), UserID: userID, TraceID: intent.TraceID, RequestID: intent.RequestID, ProjectID: intent.ProjectID, Type: intent.Type, Operation: intent.Operation, Prompt: strings.TrimSpace(intent.Prompt), Provider: intent.Provider, Model: intent.Model, InputJSON: string(intent.Input), Status: model.TaskStatusQueued, Stage: "等待队列调度", Progress: 5, WorkbenchKind: a.WorkbenchKind}
	if a.Preparation != nil {
		return t, nil
	}
	if err := r.CommitTask(t, nil, nil, a); err != nil {
		return nil, err
	}
	return publicTask(*t), nil
}
