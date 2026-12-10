package payment

import (
	"context"
	"log"
	"math"
	"time"
)

func (s *AppService) StartWorkers() {
	if s == nil {
		return
	}
	s.workerOnce.Do(func() {
		s.deps.StartWorker(func(ctx context.Context) {
			s.drainPaymentNotifications()
			notificationTicker := time.NewTicker(15 * time.Second)
			defer notificationTicker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-notificationTicker.C:
					s.drainPaymentNotifications()
				}
			}
		})
		s.deps.StartWorker(func(ctx context.Context) {
			s.reconcileExpiredPaymentOrders(ctx)
			orderTicker := time.NewTicker(15 * time.Second)
			defer orderTicker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-orderTicker.C:
					s.reconcileExpiredPaymentOrders(ctx)
					s.queryPendingPaymentOrders(ctx)
				}
			}
		})
		s.deps.StartWorker(func(ctx context.Context) {
			s.maybeRunDailyPaymentReconciliation(ctx)
			reconciliationTicker := time.NewTicker(30 * time.Minute)
			defer reconciliationTicker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-reconciliationTicker.C:
					s.maybeRunDailyPaymentReconciliation(ctx)
				}
			}
		})
	})
}

func (s *AppService) drainPaymentNotifications() {
	items, err := s.store.PendingPaymentNotifications(32)
	if err != nil {
		log.Printf("payment notification query failed: %v", err)
		return
	}
	for index := range items {
		item := &items[index]
		if err := s.processPaymentNotification(item); err != nil {
			delay := time.Duration(math.Pow(2, math.Min(float64(item.Attempts), 8))) * 5 * time.Second
			_ = s.store.RetryPaymentNotification(item.ID, safePaymentError(err), time.Now().Add(delay))
		}
	}
}

func (s *AppService) reconcileExpiredPaymentOrders(ctx context.Context) {
	orders, err := s.store.ClaimExpiredPaymentOrders(32)
	if err != nil {
		log.Printf("expired payment order claim failed: %v", err)
		return
	}
	for index := range orders {
		order := &orders[index]
		operationContext, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := s.closePaymentOrder(operationContext, order)
		cancel()
		if err != nil {
			_ = s.store.RestoreClosingPaymentOrder(order.ID, safePaymentError(err))
		}
	}
}

func (s *AppService) queryPendingPaymentOrders(ctx context.Context) {
	orders, err := s.store.PaymentOrdersNeedingQuery(time.Now().Add(-30*time.Second), 32)
	if err != nil {
		log.Printf("pending payment order query failed: %v", err)
		return
	}
	for index := range orders {
		operationContext, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := s.queryPaymentOrder(operationContext, &orders[index])
		cancel()
		if err != nil {
			log.Printf("payment order compensation query failed: order=%s error_type=%T", orders[index].ID, err)
		}
	}
}

func safePaymentError(err error) string {
	return SafeErrorCode(err)
}
