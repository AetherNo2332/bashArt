package application

import (
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
	"yingce/backend/internal/timeline"
)

type TimelineTranscriptionCreateRequest struct {
	ResourceID string `json:"resourceId"`
	Language   string `json:"language"`
	ProjectID  string `json:"projectId"`
}
type TimelineRenderCreateRequest struct {
	ProjectID string                 `json:"projectId"`
	Timeline  timeline.RenderProject `json:"timeline"`
}
type timelineRenderInput struct {
	ProjectID string                 `json:"projectId"`
	Timeline  timeline.RenderProject `json:"timeline"`
}
type timelineRenderResult struct {
	ResourceID  string `json:"resourceId"`
	FileName    string `json:"fileName"`
	Size        int64  `json:"size"`
	DurationMs  int64  `json:"durationMs"`
	SubtitleSRT string `json:"subtitleSrt,omitempty"`
}

func (s *Service) admissionReady() error {
	if err := s.ready(); err != nil {
		return err
	}
	if s.effects.Draining() {
		return &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	return nil
}
func (s *Service) CreateTimelineTranscriptionTask(user string, req TimelineTranscriptionCreateRequest) (*model.Task, error) {
	if err := s.admissionReady(); err != nil {
		return nil, err
	}
	if err := s.effects.RequireTranscription(); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.ResourceID)
	if id == "" {
		return nil, kernel.BadAuthRequest("必须指定待转写媒体")
	}
	row, err := s.media.Resource(user, id)
	if err != nil || row == nil {
		return nil, kernel.BadAuthRequest("无法读取待转写媒体，可能已被删除")
	}
	if !IsTranscribableMime(row.MimeType) {
		return nil, kernel.BadAuthRequest("仅支持音视频文件转写")
	}
	if err := s.effects.Policy(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(timelineTranscriptionInput{ResourceID: id, Language: strings.TrimSpace(req.Language)})
	if err != nil {
		return nil, err
	}
	return s.submit.SubmitLocalTask(context.Background(), user, taskapp.TaskIntent{ProjectID: req.ProjectID, Type: model.TaskTypeTimelineTranscription, Prompt: "字幕转写", Provider: "local", Model: "whisper.cpp", Input: raw}, taskapp.SubmissionAuthority{})
}
func (s *Service) PrepareTimelineRenderTask(user string, req TimelineRenderCreateRequest) (*model.Task, error) {
	if err := s.admissionReady(); err != nil {
		return nil, err
	}
	plan := timeline.BuildRenderPlan(req.Timeline)
	if !plan.HasMedia {
		return nil, kernel.BadAuthRequest("时间线没有可渲染的媒体片段")
	}
	if err := s.effects.Policy(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(timelineRenderInput{ProjectID: strings.TrimSpace(req.ProjectID), Timeline: req.Timeline})
	if err != nil {
		return nil, err
	}
	return &model.Task{ID: kernel.NewID(), UserID: user, ProjectID: strings.TrimSpace(req.ProjectID), Type: model.TaskTypeTimelineRender, Status: model.TaskStatusQueued, Stage: "等待队列调度", Progress: 5, Prompt: "时间线渲染", Provider: "local", Model: "ffmpeg", InputJSON: string(raw)}, nil
}
func (s *Service) CreateTimelineRenderTask(user string, req TimelineRenderCreateRequest) (*model.Task, error) {
	value, err := s.PrepareTimelineRenderTask(user, req)
	if err != nil {
		return nil, err
	}
	return s.submit.SubmitLocalTask(context.Background(), user, taskapp.TaskIntent{ProjectID: value.ProjectID, Type: value.Type, Prompt: value.Prompt, Provider: value.Provider, Model: value.Model, Input: json.RawMessage(value.InputJSON)}, taskapp.SubmissionAuthority{})
}
