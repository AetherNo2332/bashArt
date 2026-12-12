package application

import (
	"context"
	"errors"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
)

func (s *ReplayService) CachedTaskTextReplay(ctx context.Context, userID, taskID string, after int64) (*TextReplayResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value, err := s.cache.Get(ctx, ReplayCacheKey{userID, taskID, after}, func(ctx context.Context) (*TextReplayResult, int, error) {
		replay, err := text.LoadReplay(ctx, s.store, userID, taskID, after)
		if err != nil {
			return nil, 0, err
		}
		return replayResult(replay), text.EstimateReplayBytes(replay), nil
	})
	if errors.Is(err, ErrReplayCacheBusy) {
		return nil, &kernel.AppError{Status: 503, Code: 503, Message: "任务状态查询繁忙，请稍后重试", Retryable: true}
	}
	if err != nil {
		return nil, err
	}
	cloned := *value
	cloned.Deltas = append([]model.TaskTextDelta(nil), value.Deltas...)
	return &cloned, nil
}
func (s *ReplayService) ClearReplayCache() int { return s.cache.ClearAndCount() }
func replayResult(replay *text.ReplayResult) *TextReplayResult {
	var deltas []model.TaskTextDelta
	if replay.Deltas != nil {
		deltas = make([]model.TaskTextDelta, 0, len(replay.Deltas))
		for _, d := range replay.Deltas {
			deltas = append(deltas, model.TaskTextDelta{ID: d.ID, UserID: d.UserID, TaskID: d.TaskID, Sequence: d.Sequence, Content: d.Content, ByteCount: d.ByteCount, CreatedAt: d.CreatedAt, ExpiresAt: d.ExpiresAt})
		}
	}
	return &TextReplayResult{Deltas: deltas, TextDraft: replay.TextDraft, FinalText: replay.FinalText, Complete: replay.Complete, Status: model.TaskStatus(replay.Status), Stage: replay.Stage, Progress: replay.Progress, Error: replay.Error}
}
