package billing

import (
	"context"
	"log"
	"log/slog"
	"time"
)

func (s *Application) AuditBillingReview() error {
	if err := s.ready(); err != nil {
		return err
	}
	stats, err := s.deps.StaleReview(time.Now(), BillingReviewStaleAfter)
	if err != nil {
		return err
	}
	line, ok := FormatStaleReview(StaleReviewSummary{
		StaleOrders: stats.StaleOrders,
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

func (s *Application) StartBillingReviewAudit() {
	if err := s.ready(); err != nil {
		slog.Error("billing runtime unavailable", "error", err)
		return
	}
	audit := func() {
		if err := s.AuditBillingReview(); err != nil {
			log.Printf("billing review audit failed: %v", err)
		}
	}
	s.deps.StartWorker(func(ctx context.Context) {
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
