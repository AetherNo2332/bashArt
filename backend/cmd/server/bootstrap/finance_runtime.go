package bootstrap

import (
	"context"
	"net/url"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/financestore"
	taskmod "yingce/backend/internal/task"
)

func newFinanceRuntime(repo *repository.Repository, svc *Host) (*billing.Application, error) {
	if repo == nil || svc == nil {
		return nil, billing.ErrUnavailable
	}
	feature := svc.Platform()
	if feature == nil || feature.Coordinator == nil {
		return nil, billing.ErrUnavailable
	}
	mail := svc.AuthApplication
	if mail == nil {
		return nil, billing.ErrUnavailable
	}
	worker := svc.Process.Worker()
	if worker == nil {
		return nil, billing.ErrUnavailable
	}
	store := financestore.New(repo)
	return billing.NewApplication(billing.ApplicationDeps{
		Store: store, Consumption: store,
		AutoRefundStore: func(ctx context.Context) billing.AutoRefundStore {
			return financestore.New(repo.WithContext(ctx))
		},
		StaleReview: func(now time.Time, age time.Duration) (billing.StaleReviewSummary, error) {
			stats, err := repo.StaleBillingReviewStats(now, age)
			return billing.StaleReviewSummary{StaleOrders: stats.Total(), Reserved: stats.Reserved, Running: stats.Running, Uncertain: stats.Uncertain, Oldest: stats.Oldest}, err
		},
		Feature: feature, RequireAdmin: svc.RequireAdmin,
		Audit: func(record billing.AuditRecord) error {
			event, err := channeladmin.NewAdminAuditEvent(record.Actor, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
			if err != nil {
				return err
			}
			return repo.AppendAdminAudit(event)
		},
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret,
		StartWorker:        worker.GoLoop,
		AcquireReportLease: feature.Coordinator.Acquire,
		Mail:               mail, SanitizeNote: taskmod.UserFacingError, PublicSiteURL: financePublicSiteURL,
	})
}

func financePublicSiteURL() string {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL")), "/")
	parsed, err := url.Parse(raw)
	if raw == "" || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return ""
	}
	return raw
}
