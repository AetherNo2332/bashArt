package app

import (
	"context"
	"errors"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider/text"
)

type textReplayCacheKey struct {
	userID, taskID string
	after          int64
}

func (s *Service) initReadCaches() {
	s.readCachesOnce.Do(func() {
		s.concurrencyReadCache = platform.NewBoundedReadCache[string, platform.RuntimeTaskPolicy](1, 1024, 1, 2*time.Second)
		s.textReplayReadCache = platform.NewBoundedReadCache[textReplayCacheKey, *TextReplayResult](256, 8<<20, 8, 750*time.Millisecond)
		s.routeVersionReadCache = platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond)
	})
}

// SSE 展示专用，不用于写路径和权限决策；userID 进入 key，回源仍检查任务归属。
// 游标保留在 key 中，避免重连读取到其他客户端已经越过的增量窗口。
func (s *Service) CachedTaskTextReplay(ctx context.Context, userID, taskID string, after int64) (*TextReplayResult, error) {
	s.initReadCaches()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value, err := s.textReplayReadCache.Get(ctx, textReplayCacheKey{userID, taskID, after}, func(ctx context.Context) (*TextReplayResult, int, error) {
		repo := s.repo.WithContext(ctx)
		replay, err := text.LoadReplay(ctx, textReplayStore{repo: repo}, userID, taskID, after)
		if err != nil {
			return nil, 0, err
		}
		return textReplayResultFromDomain(replay), text.EstimateReplayBytes(replay), nil
	})
	if errors.Is(err, platform.ErrReadCacheBusy) {
		return nil, &AppError{Status: 503, Code: 503, Message: "任务状态查询繁忙，请稍后重试", Retryable: true}
	}
	if err != nil {
		return nil, err
	}
	copy := *value
	copy.Deltas = append([]model.TaskTextDelta(nil), value.Deltas...)
	return &copy, nil
}
