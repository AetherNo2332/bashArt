package app

import (
	"context"
	"log"
	"time"

	"yingce/backend/internal/billing"
)

const billingReviewStaleAfter = billing.BillingReviewStaleAfter

func (s *Service) AuditBillingReview() error {
	stats, err := s.repo.StaleBillingReviewStats(time.Now(), billingReviewStaleAfter)
	if err != nil {
		return err
	}
	line, ok := billing.FormatStaleReview(billing.StaleReviewSummary{
		StaleOrders: stats.Total(),
		Reserved:    stats.Reserved,
		Running:     stats.Running,
		Uncertain:   stats.Uncertain,
		Oldest:      stats.Oldest,
	})
	if !ok {
		return nil
	}
	log.Print(line)
	return nil
}

func (s *Service) startBillingReviewAudit(ctx context.Context) {
	audit := func() {
		if err := s.AuditBillingReview(); err != nil {
			log.Printf("billing review audit failed: %v", err)
		}
	}
	s.runWorkerLoop(func(ctx context.Context) {
		audit()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				audit()
			}
		}
	})
}
