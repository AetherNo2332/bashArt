package billing

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing/credit"
	"yingce/backend/internal/billing/order"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var (
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrRedeemCodeInvalid   = errors.New("redeem code invalid")
	ErrUnavailable         = kernel.NewAppError(503, "积分服务运行时依赖未配置")
)

type FinanceQuery struct {
	Keyword string
	Status  string
	Page    int
	Limit   int
}

// FinanceStore exposes existing atomic writes; transaction handles stay in the host.
type FinanceStore interface {
	credit.WalletStore
	credit.RewardStore
	credit.SettingStore
	order.ResolutionStore
	RedeemCode(string, string, string) (*model.CreditAccount, error)
	CreateRedeemBatch(*model.RedeemBatch, []model.RedeemCode) error
	RedeemBatch(string) (*model.RedeemBatch, error)
	AdminRedeemCodes(string, string, int, int) ([]RedeemCodeRow, int64, error)
	AdminRedeemBatches(string, string, int, int) ([]model.RedeemBatch, int64, error)
	User(string) (*model.User, error)
	UsersByIDs([]string) (map[string]model.User, error)
	AdjustCredits(string, string, int64, string) (*model.CreditAccount, error)
	AdminBillingOrders(string, string, int, int) ([]model.BillingOrder, int64, error)
	DisableRedeemBatch(string, time.Time) (int64, error)
	DisableRedeemCode(string, string, time.Time) (bool, error)
	ReserveBillingOrder(*model.BillingOrder) error
}

type AutoRefundCursor struct {
	CreatedAt time.Time
	ID        string
}

type AutoRefundStore interface {
	order.AutoRefundSettingStore
	AutoRefundableBillingOrders(int, *AutoRefundCursor) ([]AutoRefundCursor, error)
	AutoRefundBillingOrder(string, string) (bool, error)
}

type ConsumptionLedgerRow struct {
	Type               model.CreditLedgerType
	AmountMicrocredits int64
	Model              string
	Scene              string
	Capability         string
	BillingOrderID     string
	CreatedAt          time.Time
}

type ConsumptionStore interface {
	UserNotificationSetting(string) (*model.UserNotificationSetting, error)
	SaveConsumptionReportSubscription(string, bool) (*model.UserNotificationSetting, error)
	ConsumptionLedger(string, time.Time, time.Time) ([]ConsumptionLedgerRow, error)
	ConsumptionReportCandidates(string, time.Time, time.Time, int) ([]model.User, error)
	ClaimConsumptionReport(string, string) (bool, error)
	CreditAccount(string) (*model.CreditAccount, error)
}

type MailPort interface {
	EmailEnabled() (bool, error)
	EmailBrandName() string
	SendSystemEmail(auth.EmailDelivery) error
	CleanupEmailLogs() (int64, error)
}

type CreditFeature interface {
	FeatureEnabled(string) (bool, error)
	RequireFeature(string) error
}

type AuditRecord struct {
	Actor                                 *model.User
	Action, TargetType, TargetID, Summary string
	Metadata                              json.RawMessage
}

type ApplicationDeps struct {
	Store              FinanceStore
	Consumption        ConsumptionStore
	AutoRefundStore    func(context.Context) AutoRefundStore
	StaleReview        func(time.Time, time.Duration) (StaleReviewSummary, error)
	Feature            CreditFeature
	RequireAdmin       func(*model.User) error
	Audit              func(AuditRecord) error
	EncryptSecret      func(string) (string, error)
	DecryptSecret      func(string) (string, error)
	StartWorker        func(func(context.Context)) bool
	AcquireReportLease func(context.Context, string, int, time.Duration) (func(), bool, error)
	Mail               MailPort
	SanitizeNote       func(string) string
	PublicSiteURL      func() string
}

// Application owns finance policies and instance-local state. Dependencies are
// bound by the composition root before it is exposed to handlers or workers.
type Application struct {
	deps              ApplicationDeps
	redeemBatchMu     sync.Mutex
	billingAutoRefund billingAutoRefundScan
}

func NewApplication(deps ApplicationDeps) (*Application, error) {
	app := &Application{deps: deps}
	if err := app.ready(); err != nil {
		return nil, err
	}
	return app, nil
}

func nilFinancePort(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	default:
		return false
	}
}

func (s *Application) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, dep := range []any{s.deps.Store, s.deps.Consumption, s.deps.AutoRefundStore,
		s.deps.StaleReview, s.deps.Feature, s.deps.RequireAdmin, s.deps.Audit,
		s.deps.EncryptSecret, s.deps.DecryptSecret, s.deps.StartWorker,
		s.deps.AcquireReportLease, s.deps.Mail, s.deps.SanitizeNote, s.deps.PublicSiteURL} {
		if nilFinancePort(dep) {
			return ErrUnavailable
		}
	}
	return nil
}
