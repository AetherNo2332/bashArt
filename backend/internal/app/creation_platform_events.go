package app

import (
	"context"
	"time"

	cp "yingce/backend/internal/creationplatform"
)

// PrunePlatformTaskEvents 清理早于 before 的事件（保留每个任务的最新一条）。
func (s *Service) PrunePlatformTaskEvents(before time.Time) (int64, error) {
	return s.repo.PrunePlatformTaskEvents(before)
}

func (s *Service) startPlatformEventPrune(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = s.PrunePlatformTaskEvents(time.Now().Add(-cp.EventRetention))
			}
		}
	})
}
