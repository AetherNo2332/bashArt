package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"
	step14task "yingce/backend/internal/task"

	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const (
	textReplayMaxEventBytes          = 64 << 10
	textReplayMaxTaskBytes           = 2 << 20
	textReplayMaxUserBytes           = 64 << 20
	textReplayMaxTaskEvents    int64 = 4096
	textReplaySuccessRetention       = text.ReplaySuccessRetention
	textReplayDraftRetention         = text.ReplayDraftRetention
)

type TextReplayResult struct {
	Deltas    []model.TaskTextDelta `json:"deltas"`
	TextDraft string                `json:"textDraft,omitempty"`
	FinalText string                `json:"finalText,omitempty"`
	Complete  bool                  `json:"complete"`
	Status    model.TaskStatus      `json:"status"`
	Stage     string                `json:"stage,omitempty"`
	Progress  int                   `json:"progress"`
	Error     string                `json:"error,omitempty"`
}

// isTextReplayTaskRequest 识别前端自管的文本持久化请求（input 带 replay=true）。
// 这类任务由前端直连模型流式生成，仅作正文的后端存档与回放，不经过 worker 队列生成。
func isTextReplayTaskRequest(input map[string]any) bool {
	return text.IsReplayRequest(input)
}

// CompleteTextReplayTask 在文本生成结束后把最终正文写入任务，收尾为 succeeded，
// 关闭 delta 写入窗口并触发 text-deltas 归并，使 queryTaskTextReplay 能读到 finalText。
func (s *Service) CompleteTextReplayTask(userID string, taskID string, text string) (*model.Task, error) {
	if strings.TrimSpace(text) == "" {
		return nil, BadAuthRequest("文本内容不能为空")
	}
	if len([]byte(text)) > textReplayMaxTaskBytes {
		return nil, BadAuthRequest("文本内容过大")
	}
	if _, err := s.repo.TaskForUser(userID, taskID); err != nil {
		return nil, err
	}
	resultJSON, _ := json.Marshal(map[string]any{"mode": "text", "text": text})
	completed, err := s.repo.CompleteTextReplayTask(userID, taskID, string(resultJSON), time.Now())
	if err != nil {
		return nil, err
	}
	if !completed {
		return nil, BadAuthRequest("该文本任务已结束或不属于你，无法完成")
	}
	if compactErr := s.finalizeTaskTextReplay(taskID, model.TaskStatusSucceeded); compactErr != nil {
		_ = s.log(userID, taskID, "error", "文本回放窗口更新失败", compactErr.Error())
	}
	return s.repo.TaskForUser(userID, taskID)
}

func (s *Service) AppendTaskTextDelta(userID string, taskID string, content string) (*model.TaskTextDelta, error) {
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return nil, err
	}
	if step14task.CapabilityFromTaskType(task.Type) != "text" {
		return nil, BadAuthRequest("只有文本生成任务支持增量回放")
	}
	if strings.TrimSpace(content) == "" {
		return nil, BadAuthRequest("文本增量不能为空")
	}
	if len([]byte(content)) > textReplayMaxEventBytes {
		return nil, BadAuthRequest("单条文本增量不能超过 64KB")
	}
	item, err := s.repo.AppendTaskTextDelta(userID, taskID, content, time.Now().Add(textReplayDraftRetention), repository.TextReplayLimits{
		MaxTaskBytes: textReplayMaxTaskBytes, MaxUserBytes: textReplayMaxUserBytes, MaxTaskEvents: textReplayMaxTaskEvents,
	})
	if errors.Is(err, repository.ErrTextReplayQuotaExceeded) {
		return nil, BadAuthRequest("文本回放增量已达到配额，请等待任务归并后继续")
	}
	if errors.Is(err, repository.ErrTextReplayClosed) {
		return nil, BadAuthRequest("已结束任务不能继续写入文本增量")
	}
	return item, err
}

func (s *Service) TaskTextReplay(userID string, taskID string, after int64) (*TextReplayResult, error) {
	replay, err := text.LoadReplay(context.Background(), textReplayStore{repo: s.repo}, userID, taskID, after)
	if err != nil {
		return nil, err
	}
	return textReplayResultFromDomain(replay), nil
}

func (s *Service) finalizeTaskTextReplay(taskID string, status model.TaskStatus) error {
	keepDraft := status == model.TaskStatusFailed || status == model.TaskStatusCancelled
	retention := textReplaySuccessRetention
	if keepDraft {
		retention = textReplayDraftRetention
	}
	err := s.repo.CompactTaskTextDeltas(taskID, time.Now().Add(retention), keepDraft)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}

func (s *Service) CleanupTaskTextReplay() (int64, error) {
	return s.repo.CleanupTaskTextDeltas(time.Now())
}

func (s *Service) AdminTextReplayStats(actor *model.User) (repository.TextReplayStats, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return repository.TextReplayStats{}, err
	}
	return s.repo.TextReplayStats()
}

func taskResultText(raw string) string {
	return text.TaskResultText(raw)
}

func (s *Service) startTextReplayCleanup(ctx context.Context) {
	cleanup := func() {
		if _, err := s.CleanupTaskTextReplay(); err != nil {
			log.Printf("text replay cleanup failed: %v", err)
		}
	}
	s.runWorkerLoop(func(ctx context.Context) {
		cleanup()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	})
}

// textReplayStore 把 repository 适配成 text.ReplayStore 端口；归属校验仍在
// repository 查询内部完成。
type textReplayStore struct{ repo *repository.Repository }

func (s textReplayStore) ReplaySnapshot(_ context.Context, userID, taskID string) (text.ReplaySnapshot, error) {
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return text.ReplaySnapshot{}, err
	}
	return text.ReplaySnapshot{
		Status: string(task.Status), Stage: task.Stage, Progress: task.Progress,
		Error: task.Error, TextDraft: task.TextDraft, ResultJSON: task.ResultJSON,
	}, nil
}

func (s textReplayStore) ReplayDeltas(_ context.Context, userID, taskID string, after int64, limit int) ([]text.ReplayDelta, error) {
	deltas, err := s.repo.TaskTextDeltas(userID, taskID, after, limit)
	if err != nil || deltas == nil {
		return nil, err
	}
	result := make([]text.ReplayDelta, 0, len(deltas))
	for _, delta := range deltas {
		result = append(result, text.ReplayDelta{
			ID: delta.ID, UserID: delta.UserID, TaskID: delta.TaskID, Sequence: delta.Sequence,
			Content: delta.Content, ByteCount: delta.ByteCount, CreatedAt: delta.CreatedAt, ExpiresAt: delta.ExpiresAt,
		})
	}
	return result, nil
}

// textReplayResultFromDomain 把域回放结果还原成 app 的 SSE 响应结构。
func textReplayResultFromDomain(replay *text.ReplayResult) *TextReplayResult {
	var deltas []model.TaskTextDelta
	if replay.Deltas != nil {
		deltas = make([]model.TaskTextDelta, 0, len(replay.Deltas))
		for _, delta := range replay.Deltas {
			deltas = append(deltas, model.TaskTextDelta{
				ID: delta.ID, UserID: delta.UserID, TaskID: delta.TaskID, Sequence: delta.Sequence,
				Content: delta.Content, ByteCount: delta.ByteCount, CreatedAt: delta.CreatedAt, ExpiresAt: delta.ExpiresAt,
			})
		}
	}
	return &TextReplayResult{
		Deltas: deltas, TextDraft: replay.TextDraft, FinalText: replay.FinalText,
		Complete: replay.Complete, Status: model.TaskStatus(replay.Status), Stage: replay.Stage,
		Progress: replay.Progress, Error: replay.Error,
	}
}
