package bootstrap

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// financeTestStore preserves the repository's atomic operations and state fences.
type financeTestStore struct{ *repository.Repository }

var _ billing.FinanceStore = (*financeTestStore)(nil)
var _ billing.AutoRefundStore = (*financeTestStore)(nil)
var _ billing.ConsumptionStore = (*financeTestStore)(nil)

type financeTestMappedError struct {
	cause  error
	target error
}

func (e *financeTestMappedError) Error() string        { return e.cause.Error() }
func (e *financeTestMappedError) Unwrap() error        { return e.cause }
func (e *financeTestMappedError) Is(target error) bool { return target == e.target }

func mapFinanceTestError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInsufficientCredits):
		return &financeTestMappedError{cause: err, target: billing.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrRedeemCodeInvalid):
		return &financeTestMappedError{cause: err, target: billing.ErrRedeemCodeInvalid}
	default:
		return err
	}
}

func (s *financeTestStore) RedeemCode(userID, hash, ip string) (*model.CreditAccount, error) {
	account, err := s.Repository.RedeemCode(userID, hash, ip)
	return account, mapFinanceTestError(err)
}

func (s *financeTestStore) AdjustCredits(userID, actorID string, amount int64, note string) (*model.CreditAccount, error) {
	account, err := s.Repository.AdjustCredits(userID, actorID, amount, note)
	return account, mapFinanceTestError(err)
}

func (s *financeTestStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapFinanceTestError(s.Repository.ReserveBillingOrder(order))
}

func (s *financeTestStore) AdminRedeemCodes(batchID, status string, limit, offset int) ([]billing.RedeemCodeRow, int64, error) {
	rows, total, err := s.Repository.AdminRedeemCodes(batchID, status, limit, offset)
	if err != nil {
		return nil, total, err
	}
	items := make([]billing.RedeemCodeRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.RedeemCodeRow{
			ID: row.ID, CodeHash: row.CodeHash, CodeSuffix: row.CodeSuffix, Status: row.Status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	return items, total, nil
}

func (s *financeTestStore) AutoRefundableBillingOrders(limit int, before *billing.AutoRefundCursor) ([]billing.AutoRefundCursor, error) {
	var cursor *repository.BillingAutoRefundCursor
	if before != nil {
		cursor = &repository.BillingAutoRefundCursor{CreatedAt: before.CreatedAt, ID: before.ID}
	}
	rows, err := s.Repository.AutoRefundableBillingOrders(limit, cursor)
	if err != nil {
		return nil, err
	}
	items := make([]billing.AutoRefundCursor, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.AutoRefundCursor{CreatedAt: row.CreatedAt, ID: row.ID})
	}
	return items, nil
}

func (s *financeTestStore) ConsumptionLedger(userID string, from, to time.Time) ([]billing.ConsumptionLedgerRow, error) {
	rows, err := s.Repository.ConsumptionLedger(userID, from, to)
	if err != nil {
		return nil, err
	}
	items := make([]billing.ConsumptionLedgerRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, billing.ConsumptionLedgerRow(row))
	}
	return items, nil
}

func newFinanceTestRuntime(repo *repository.Repository, svc *Host) (*billing.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil || svc.Platform().Coordinator == nil || svc.AuthApplication == nil || svc.Process.Worker() == nil {
		return nil, billing.ErrUnavailable
	}
	store := &financeTestStore{Repository: repo}
	return billing.NewApplication(billing.ApplicationDeps{
		Store: store, Consumption: store,
		AutoRefundStore: func(ctx context.Context) billing.AutoRefundStore {
			return &financeTestStore{Repository: repo.WithContext(ctx)}
		},
		StaleReview: func(now time.Time, age time.Duration) (billing.StaleReviewSummary, error) {
			stats, err := repo.StaleBillingReviewStats(now, age)
			return billing.StaleReviewSummary{StaleOrders: stats.Total(), Reserved: stats.Reserved, Running: stats.Running, Uncertain: stats.Uncertain, Oldest: stats.Oldest}, err
		},
		Feature: svc.Platform(), RequireAdmin: svc.RequireAdmin,
		Audit: func(record billing.AuditRecord) error {
			event, err := channeladmin.NewAdminAuditEvent(record.Actor, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
			if err != nil {
				return err
			}
			return repo.AppendAdminAudit(event)
		},
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret,
		StartWorker:        svc.Process.Worker().GoLoop,
		AcquireReportLease: svc.Platform().Coordinator.Acquire,
		Mail:               svc.AuthApplication, SanitizeNote: taskmod.UserFacingError, PublicSiteURL: financeTestPublicSiteURL,
	})
}

func financeTestPublicSiteURL() string {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL")), "/")
	parsed, err := url.Parse(raw)
	if raw == "" || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return ""
	}
	return raw
}

func injectFinanceTestRuntime(t *testing.T, svc *Host) *Host {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("finance fixture requires repository")
	}
	if svc.PlatformCoordinator() == nil {
		coordinator, err := platform.NewCoordinator("sqlite")
		if err != nil {
			t.Fatal(err)
		}
		svc.platform = platform.New(svc.repo, coordinator, platformHost{svc: svc})
	}
	if svc.dataDir == "" {
		svc.dataDir = t.TempDir()
	}
	// Auth is an injected owner now; retain callers' custom mail senders.
	if svc.AuthApplication == nil {
		svc.AuthApplication = auth.New(svc.repo, legacyFixtureStep16AuthHost{svc: svc}, nil)
	}
	injectStep15MediaTestRuntime(t, svc)
	runtime, err := newFinanceTestRuntime(svc.repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	svc.BillingApplication = runtime
	return svc
}
