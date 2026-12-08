package app

import (
	"context"
	"time"
)

const arkPortraitWorkerInterval = 30 * time.Second

// startArkPortraitWorker 定期结束过期的真人认证会话并退回冻结积分，同时查询方舟审核中的素材，
// 通过后写入素材库；用户不必停留在页面上。
func (s *Service) startArkPortraitWorker() {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(arkPortraitWorkerInterval)
		defer ticker.Stop()
		for {
			s.arkService().RunMaintenance(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

// runArkPortraitMaintenance 是 RunMaintenance 的 app 内转发，供启动循环与测试调用。
func (s *Service) runArkPortraitMaintenance(ctx context.Context) {
	s.arkService().RunMaintenance(ctx)
}
