package billing

import (
	"context"
	"log/slog"
	"sync"
	"time"
	"yingce/backend/internal/model"
)

func (s *Application) BillingAutoRefundSetting(ctx context.Context) (BillingAutoRefundSetting, error) {
	if err := s.ready(); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	return LoadBillingAutoRefundSetting(s.deps.AutoRefundStore(ctx))
}

func (s *Application) AdminBillingAutoRefundSetting(actor *model.User) (BillingAutoRefundSetting, error) {
	if err := s.ready(); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	return s.BillingAutoRefundSetting(context.Background())
}

func (s *Application) UpdateBillingAutoRefundSetting(actor *model.User, req BillingAutoRefundSetting) (BillingAutoRefundSetting, error) {
	if err := s.ready(); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	if err := SaveBillingAutoRefundSetting(s.deps.Store, actor.ID, req.Enabled); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	summary := BillingAutoRefundAuditSummary(req.Enabled)
	if err := s.appendAudit(actor, "billing_auto_refund.update", "system_setting", BillingAutoRefundSettingKey, summary, map[string]any{"enabled": req.Enabled}); err != nil {
		return BillingAutoRefundSetting{}, err
	}
	if req.Enabled {
		// 开启后立即跑一轮，不必等下一个扫描周期。
		s.deps.StartWorker(func(ctx context.Context) { s.AutoRefundReviewBilling(ctx) })
	}
	return s.BillingAutoRefundSetting(context.Background())
}

func (s *Application) StartBillingAutoRefundWorker() {
	if err := s.ready(); err != nil {
		slog.Error("billing runtime unavailable", "error", err)
		return
	}
	s.deps.StartWorker(func(ctx context.Context) {
		ticker := time.NewTicker(AutoRefundInterval)
		defer ticker.Stop()
		for {
			s.AutoRefundReviewBilling(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

type billingAutoRefundScan struct {
	mu       sync.Mutex
	cursor   *AutoRefundCursor
	failures map[string]billingAutoRefundFailure
}

type billingAutoRefundFailure struct {
	delay   time.Duration
	retryAt time.Time
}

// 退避仅为实例内减载，不作为账务事实源；容量满时淘汰最早可重试的条目。
func (scan *billingAutoRefundScan) recordFailure(id string, now time.Time) {
	if scan.failures == nil {
		scan.failures = make(map[string]billingAutoRefundFailure)
	}
	previous, exists := scan.failures[id]
	if !exists && len(scan.failures) >= AutoRefundBatch*10 {
		var oldestID string
		var oldest time.Time
		for key, failure := range scan.failures {
			if oldestID == "" || failure.retryAt.Before(oldest) {
				oldestID, oldest = key, failure.retryAt
			}
		}
		delete(scan.failures, oldestID)
	}
	delay := min(max(previous.delay*2, 2*time.Minute), time.Hour)
	scan.failures[id] = billingAutoRefundFailure{delay: delay, retryAt: now.Add(delay)}
}

// AutoRefundReviewBilling 退回审核队列中可安全自动处理的冻结积分。
// 只处理通用任务已失败或取消且没有作品交付证据的订单；其余保留人工核对。
// 每轮重新读取开关，关闭后下一轮立即停止。
func (s *Application) AutoRefundReviewBilling(ctx context.Context) int {
	if err := s.ready(); err != nil {
		slog.Error("billing runtime unavailable", "error", err)
		return 0
	}
	scan := &s.billingAutoRefund
	// 管理员即时触发和定时扫描不叠加，也不堆积等待 goroutine。
	if !scan.mu.TryLock() {
		return 0
	}
	defer scan.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	setting, err := s.BillingAutoRefundSetting(ctx)
	if err != nil {
		slog.Warn("billing auto refund setting load failed", "error", err)
		return 0
	}
	if !setting.Enabled {
		scan.cursor, scan.failures = nil, nil
		return 0
	}
	orders, err := s.deps.AutoRefundStore(ctx).AutoRefundableBillingOrders(AutoRefundBatch, scan.cursor)
	if err != nil {
		slog.Warn("billing auto refund query failed", "error", err)
		return 0
	}
	refunded := 0
	for _, order := range orders {
		if ctx.Err() != nil {
			return refunded
		}
		if failure := scan.failures[order.ID]; !time.Now().Before(failure.retryAt) {
			attemptCtx, cancelAttempt := context.WithTimeout(ctx, 5*time.Second)
			changed, err := s.deps.AutoRefundStore(attemptCtx).AutoRefundBillingOrder(order.ID, AutoRefundNote)
			cancelAttempt()
			if ctx.Err() != nil && err != nil {
				return refunded
			}
			if err != nil {
				scan.recordFailure(order.ID, time.Now())
				slog.Warn("billing auto refund failed", "orderId", order.ID, "error", err)
			} else {
				delete(scan.failures, order.ID)
				if changed {
					refunded++
				}
			}
		}
		// 失败和冷却条目也推进游标，不能让它们长期挡住下一页。
		scan.cursor = &AutoRefundCursor{CreatedAt: order.CreatedAt, ID: order.ID}
	}
	if len(orders) < AutoRefundBatch {
		scan.cursor = nil
	}
	return refunded
}
