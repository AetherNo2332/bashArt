package handler

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type TaskTextReplayPort interface {
	CachedTaskTextReplay(context.Context, string, string, int64) (*service.TextReplayResult, error)
}

type TaskWritePort interface {
	TaskTextReplayPort
	SubmitTaskRaw(userID string, request json.RawMessage, traceID, requestID string) (*model.Task, error)
	AdminTextReplayStats(*model.User) (json.RawMessage, error)
	CreateTimelineTranscriptionTask(string, service.TimelineTranscriptionCreateRequest) (*model.Task, error)
	CreateTimelineRenderTaskRaw(string, json.RawMessage) (*model.Task, error)
	AppendTaskTextDelta(string, string, string) (*model.TaskTextDelta, error)
	TaskTextReplay(string, string, int64) (*service.TextReplayResult, error)
	RetryTask(string, string) (*model.Task, error)
	RecoverTaskMedia(string, string) (*model.Task, error)
	QueryFailedVideoTask(context.Context, string, string) (*service.ProviderTaskQueryResult, error)
	CancelTask(context.Context, string, string) (*model.Task, error)
	CompleteTextReplayTask(string, string, string) (*model.Task, error)
	TaskLogs(string, string) ([]model.TaskLog, error)
}

type TaskWritePorts struct {
	Identity CurrentUserReader
	Tasks    TaskWritePort
}
