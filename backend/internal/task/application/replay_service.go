package application

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
)

type ReplayService struct {
	store   ReplayStore
	cache   ReplayCache
	effects ReplayEffects
}

func replayNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func NewReplayService(d ReplayDependencies) (*ReplayService, error) {
	if replayNil(d.Store) || replayNil(d.Cache) || d.Effects.RequireAdmin == nil || d.Effects.Log == nil || d.Effects.RunLoop == nil {
		return nil, ErrReplayUnavailable
	}
	return &ReplayService{store: d.Store, cache: d.Cache, effects: d.Effects}, nil
}
func (s *ReplayService) CompleteTextReplayTask(userID, taskID, content string) (*model.Task, error) {
	if strings.TrimSpace(content) == "" {
		return nil, kernel.BadAuthRequest("文本内容不能为空")
	}
	if len([]byte(content)) > ReplayMaxTaskBytes {
		return nil, kernel.BadAuthRequest("文本内容过大")
	}
	ctx := context.Background()
	if _, err := s.store.TaskForUser(ctx, userID, taskID); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(struct {
		Mode string `json:"mode"`
		Text string `json:"text"`
	}{"text", content})
	if err != nil {
		return nil, err
	}
	completed, err := s.store.CompleteReplay(ctx, userID, taskID, string(raw), time.Now())
	if err != nil {
		return nil, err
	}
	if !completed {
		return nil, kernel.BadAuthRequest("该文本任务已结束或不属于你，无法完成")
	}
	if err := s.FinalizeTaskTextReplay(taskID, model.TaskStatusSucceeded); err != nil {
		_ = s.effects.Log(userID, taskID, "error", "文本回放窗口更新失败", err.Error())
	}
	return s.store.TaskForUser(ctx, userID, taskID)
}
func (s *ReplayService) AppendTaskTextDelta(userID, taskID, content string) (*model.TaskTextDelta, error) {
	ctx := context.Background()
	row, err := s.store.TaskForUser(ctx, userID, taskID)
	if err != nil {
		return nil, err
	}
	if taskmod.CapabilityFromTaskType(row.Type) != "text" {
		return nil, kernel.BadAuthRequest("只有文本生成任务支持增量回放")
	}
	if strings.TrimSpace(content) == "" {
		return nil, kernel.BadAuthRequest("文本增量不能为空")
	}
	if len([]byte(content)) > ReplayMaxEventBytes {
		return nil, kernel.BadAuthRequest("单条文本增量不能超过 64KB")
	}
	item, err := s.store.AppendTextDelta(ctx, userID, taskID, content, time.Now().Add(text.ReplayDraftRetention), ReplayLimits{ReplayMaxTaskBytes, ReplayMaxUserBytes, ReplayMaxTaskEvents})
	if errors.Is(err, ErrReplayQuota) {
		return nil, kernel.BadAuthRequest("文本回放增量已达到配额，请等待任务归并后继续")
	}
	if errors.Is(err, ErrReplayClosed) {
		return nil, kernel.BadAuthRequest("已结束任务不能继续写入文本增量")
	}
	return item, err
}
func (s *ReplayService) TaskTextReplay(userID, taskID string, after int64) (*TextReplayResult, error) {
	value, err := text.LoadReplay(context.Background(), s.store, userID, taskID, after)
	if err != nil {
		return nil, err
	}
	return replayResult(value), nil
}
func (s *ReplayService) FinalizeTaskTextReplay(taskID string, status model.TaskStatus) error {
	keep := status == model.TaskStatusFailed || status == model.TaskStatusCancelled
	retention := text.ReplaySuccessRetention
	if keep {
		retention = text.ReplayDraftRetention
	}
	err := s.store.CompactTextDeltas(context.Background(), taskID, time.Now().Add(retention), keep)
	if errors.Is(err, ErrReplayNotFound) {
		return nil
	}
	return err
}
func (s *ReplayService) CleanupTaskTextReplay() (int64, error) {
	return s.store.CleanupTextDeltas(context.Background(), time.Now())
}
func (s *ReplayService) AdminTextReplayStats(actor *model.User) (ReplayStats, error) {
	if err := s.effects.RequireAdmin(actor); err != nil {
		return ReplayStats{}, err
	}
	return s.store.TextReplayStats(context.Background())
}
func (s *ReplayService) Start(ctx context.Context) {
	// The host starts this loop after its worker lifecycle accepts Start.
	// Register again after Stop/Start; a process-lifetime Once would prevent it.
	s.effects.RunLoop(func(workerCtx context.Context) {
		cleanup := func() {
			if _, err := s.CleanupTaskTextReplay(); err != nil {
				log.Printf("text replay cleanup failed: %v", err)
			}
		}
		cleanup()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	})
}
