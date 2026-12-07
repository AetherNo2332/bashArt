package payment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// fakeStore is an in-memory ResultStore/NotificationStore/OrderStore used to
// assert the domain rules without a database.
type fakeStore struct {
	orders        map[string]*model.PaymentOrder // by merchant order number
	configs       map[string]*model.PaymentProviderConfig
	products      map[string]*model.TopupProduct
	notifications map[string]*model.PaymentNotification
	credits       int
	closed        map[string]string
	retries       int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		orders: map[string]*model.PaymentOrder{}, configs: map[string]*model.PaymentProviderConfig{},
		products: map[string]*model.TopupProduct{}, notifications: map[string]*model.PaymentNotification{},
		closed: map[string]string{},
	}
}

func (s *fakeStore) addOrder(order *model.PaymentOrder) {
	s.orders[order.MerchantOrderNo] = order
}

func (s *fakeStore) PaymentOrder(id string) (*model.PaymentOrder, error) {
	for _, order := range s.orders {
		if order.ID == id {
			return order, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *fakeStore) PaymentOrderByMerchant(providerID, merchantOrderNo string) (*model.PaymentOrder, error) {
	order, ok := s.orders[merchantOrderNo]
	if !ok || order.ProviderID != providerID {
		return nil, gorm.ErrRecordNotFound
	}
	return order, nil
}

func (s *fakeStore) CompletePaymentOrder(providerID, merchantOrderNo string, evidence Evidence) (*model.PaymentOrder, bool, error) {
	order, err := s.PaymentOrderByMerchant(providerID, merchantOrderNo)
	if err != nil {
		return nil, false, err
	}
	if order.Status == model.PaymentOrderCredited {
		return order, false, nil
	}
	order.Status = model.PaymentOrderCredited
	trade := evidence.ProviderTradeNo
	order.ProviderTradeNo = &trade
	s.credits += int(order.CreditsMicrocredits)
	return order, true, nil
}

func (s *fakeStore) MarkPaymentOrderClosed(id, providerStatus string) error {
	for _, order := range s.orders {
		if order.ID == id {
			order.Status = model.PaymentOrderClosed
		}
	}
	s.closed[id] = providerStatus
	return nil
}

func (s *fakeStore) RecordPaymentQuery(string, string) error { return nil }

func (s *fakeStore) PaymentProviderConfig(id string) (*model.PaymentProviderConfig, error) {
	config, ok := s.configs[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return config, nil
}

func (s *fakeStore) SaveVerifiedPaymentNotification(notification *model.PaymentNotification) (bool, error) {
	key := notification.ProviderID + "/" + notification.ProviderEventID
	if _, exists := s.notifications[key]; exists {
		return false, nil
	}
	s.notifications[key] = notification
	return true, nil
}

func (s *fakeStore) CompletePaymentNotification(string) error { return nil }

func (s *fakeStore) RetryPaymentNotification(string, string, time.Time) error {
	s.retries++
	return nil
}

func (s *fakeStore) TopupProduct(id string) (*model.TopupProduct, error) {
	product, ok := s.products[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return product, nil
}

func (s *fakeStore) ActivePaymentOrderCount(string) (int64, error) { return 0, nil }

type fakeProvider struct {
	descriptor   Descriptor
	notification Notification
	query        func(QueryRequest) (Result, error)
	closeErr     error
	closeCalls   int
}

func (p *fakeProvider) Descriptor() Descriptor      { return p.descriptor }
func (p *fakeProvider) ValidateConfig(Config) error { return nil }

func (p *fakeProvider) CreateOrder(context.Context, Config, CreateRequest) (Checkout, error) {
	return Checkout{}, nil
}

func (p *fakeProvider) QueryOrder(_ context.Context, _ Config, request QueryRequest) (Result, error) {
	if p.query != nil {
		return p.query(request)
	}
	return Result{MerchantOrderNo: request.MerchantOrderNo}, nil
}

func (p *fakeProvider) CloseOrder(_ context.Context, _ Config, request CloseRequest) (Result, error) {
	p.closeCalls++
	if p.closeErr != nil {
		return Result{}, p.closeErr
	}
	return Result{MerchantOrderNo: request.MerchantOrderNo, Closed: true, ProviderStatus: "CLOSED"}, nil
}

func (p *fakeProvider) VerifyNotification(context.Context, Config, http.Header, []byte) (Notification, error) {
	return p.notification, nil
}

func (p *fakeProvider) DownloadTradeBill(context.Context, Config, time.Time) ([]BillRecord, error) {
	return nil, nil
}

func paidOrder() *model.PaymentOrder {
	return &model.PaymentOrder{
		ID: "order", MerchantOrderNo: "merchant", ProviderID: "test", ProviderConfigID: "config",
		Status: model.PaymentOrderPending, AmountFen: 4900, Currency: "CNY",
		ChargeAmountFen: 4900, ChargeCurrency: "CNY", CreditsMicrocredits: 1_000_000,
	}
}

func paidResult(amount int64) Result {
	return Result{MerchantOrderNo: "merchant", ProviderTradeNo: "trade", ProviderStatus: "SUCCESS", AmountFen: amount, Currency: "CNY", Paid: true}
}

func TestApplyResultRejectsTamperedAmount(t *testing.T) {
	store := newFakeStore()
	store.addOrder(paidOrder())
	if _, _, err := ApplyResult(store, CreditHooks{}, "test", paidResult(4800)); !errors.Is(err, ErrEvidenceMismatch) {
		t.Fatalf("tampered amount error = %v, want ErrEvidenceMismatch", err)
	}
	if store.credits != 0 {
		t.Fatalf("tampered payment credited %d microcredits", store.credits)
	}
	if _, _, err := ApplyResult(store, CreditHooks{}, "test", paidResult(4900)); err != nil {
		t.Fatalf("matching payment: %v", err)
	}
	if store.credits != 1_000_000 {
		t.Fatalf("credited %d microcredits, want 1000000", store.credits)
	}
}

func TestDuplicateNotificationCreditsOnce(t *testing.T) {
	store := newFakeStore()
	store.addOrder(paidOrder())
	normalized, err := json.Marshal(paidResult(4900))
	if err != nil {
		t.Fatal(err)
	}
	notification := &model.PaymentNotification{ID: "inbox", ProviderID: "test", NormalizedJSON: string(normalized), Status: model.PaymentNotificationPending}
	for attempt := 0; attempt < 3; attempt++ {
		if err := ProcessNotification(store, CreditHooks{}, notification); err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}
	if store.credits != 1_000_000 {
		t.Fatalf("duplicate notifications credited %d microcredits", store.credits)
	}
}

func TestAcceptNotificationDeduplicatesProviderEvent(t *testing.T) {
	store := newFakeStore()
	order := paidOrder()
	store.addOrder(order)
	store.configs["config"] = &model.PaymentProviderConfig{ID: "config", ProviderID: "test"}
	provider := &fakeProvider{descriptor: Descriptor{ID: "test"}, notification: Notification{EventID: "event", Result: paidResult(4900)}}
	deps := NotificationDeps{
		Provider: func(id string) (Provider, bool) { return provider, id == "test" },
		Store:    store,
		Decrypt:  func(*model.PaymentProviderConfig) (Config, error) { return Config{}, nil },
		Encrypt:  func(value string) (string, error) { return value, nil },
		Hooks:    CreditHooks{},
		NewID:    func() string { return "inbox" },
		Now:      time.Now,
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := AcceptNotification(context.Background(), deps, "test", "config", nil, []byte(`{"paid":true}`)); err != nil {
			t.Fatalf("accept %d: %v", attempt, err)
		}
	}
	if len(store.notifications) != 1 || store.credits != 1_000_000 {
		t.Fatalf("notifications=%d credits=%d, want one inbox row and one credit", len(store.notifications), store.credits)
	}
}

func prepareDeps(store *fakeStore, provider *fakeProvider, enabled bool) OrderDeps {
	return OrderDeps{
		Product: func(string) (*model.TopupProduct, error) {
			return &model.TopupProduct{ID: "product", Name: "100 积分", Kind: model.TopupProductKindCredits, AmountFen: 700, Currency: "USD", CreditsMicrocredits: 100_000_000, Enabled: true}, nil
		},
		RequireCreditsFeature: func() error { return nil },
		Provider:              func(string) (Provider, bool) { return provider, true },
		ProviderState: func(Descriptor) (ProviderState, error) {
			return ProviderState{Enabled: enabled, Configured: true, Config: &model.PaymentProviderConfig{ID: "config", CloseAfterMinutes: 30}}, nil
		},
		DecryptConfig:   func(*model.PaymentProviderConfig) (Config, error) { return Config{}, nil },
		ProviderOptions: func(string, Config) (ProviderOptions, error) { return ProviderOptions{SettlementCurrency: "CNY"}, nil },
		RateMicros:      func() (int64, error) { return 7_200_000, nil },
		ActiveOrders:    store.ActivePaymentOrderCount,
		NewID:           func() string { return "generated" },
		Now:             time.Now,
	}
}

func TestPrepareOrderFailsClosedWhenProviderDisabled(t *testing.T) {
	store := newFakeStore()
	provider := &fakeProvider{descriptor: Descriptor{ID: "test"}}
	_, _, _, err := PrepareOrder(prepareDeps(store, provider, false), OrderInput{
		UserID: "user", ProductID: "product", ProviderID: "test", IdempotencyKey: "key",
	})
	if !errors.Is(err, ErrProviderNotEnabled) {
		t.Fatalf("disabled provider error = %v, want ErrProviderNotEnabled", err)
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("disabled provider status = %v, want 403", err)
	}
}

func TestPrepareOrderSnapshotsChargeAmount(t *testing.T) {
	store := newFakeStore()
	provider := &fakeProvider{descriptor: Descriptor{ID: "test", CheckoutMode: "qr_code"}}
	order, _, _, err := PrepareOrder(prepareDeps(store, provider, true), OrderInput{
		UserID: "user", ProductID: "product", ProviderID: "test", IdempotencyKey: "key",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 700 USD cents at 7.2 CNY/USD = 5040 CNY cents.
	if order.ChargeAmountFen != 5040 || order.ChargeCurrency != "CNY" || order.Currency != "USD" {
		t.Fatalf("charge snapshot = %d %s (product %s)", order.ChargeAmountFen, order.ChargeCurrency, order.Currency)
	}
}

func TestCloseOrderRequiresConfirmedOutcome(t *testing.T) {
	for _, tc := range []struct {
		name      string
		query     func(QueryRequest) (Result, error)
		closeErr  error
		wantErr   bool
		wantState model.PaymentOrderStatus
		wantClose int
	}{
		{"ambiguous_query", func(QueryRequest) (Result, error) { return Result{}, errors.New("boom") }, nil, true, model.PaymentOrderPending, 0},
		{"confirmed_missing", func(QueryRequest) (Result, error) { return Result{}, ErrOrderNotFound }, ErrOrderNotFound, false, model.PaymentOrderClosed, 1},
		{"ambiguous_close", func(QueryRequest) (Result, error) { return Result{}, ErrOrderNotFound }, errors.New("boom"), true, model.PaymentOrderPending, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			order := paidOrder()
			store.addOrder(order)
			provider := &fakeProvider{descriptor: Descriptor{ID: "test"}, query: tc.query, closeErr: tc.closeErr}
			deps := CloseDeps{
				Runtime: func(*model.PaymentOrder) (Runtime, error) {
					return Runtime{Provider: provider, Values: Config{}, Config: &model.PaymentProviderConfig{ID: "config"}}, nil
				},
				Store: store,
				Apply: func(providerID string, result Result) (*model.PaymentOrder, bool, error) {
					return ApplyResult(store, CreditHooks{}, providerID, result)
				},
			}
			err := CloseOrder(context.Background(), deps, order)
			if (err != nil) != tc.wantErr {
				t.Fatalf("close error = %v, wantErr %v", err, tc.wantErr)
			}
			if order.Status != tc.wantState {
				t.Fatalf("order status = %s, want %s", order.Status, tc.wantState)
			}
			if provider.closeCalls != tc.wantClose {
				t.Fatalf("close calls = %d, want %d", provider.closeCalls, tc.wantClose)
			}
		})
	}
}

func TestReconciliationReportsEveryDifference(t *testing.T) {
	store := newFakeStore()
	credited := paidOrder()
	credited.Status = model.PaymentOrderCredited
	trade := "trade"
	credited.ProviderTradeNo = &trade
	store.addOrder(credited)
	deps := ReconcileDeps{
		Store: store,
		Confirm: func(context.Context, string) (Result, error) {
			return Result{}, errors.New("must not confirm credited orders")
		},
		NewID: func() string { return "item" },
		Now:   time.Now,
	}
	records := []BillRecord{
		{MerchantOrderNo: "unknown", ProviderTradeNo: "x", AmountFen: 100, Currency: "CNY"},
		{MerchantOrderNo: "merchant", ProviderTradeNo: "trade", AmountFen: 4800, Currency: "CNY"},
	}
	comparison, err := CompareReconciliation(context.Background(), deps, "run", "test", time.Now(), records, []model.PaymentOrder{*credited})
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Matched != 0 || comparison.Recovered != 0 || comparison.Failed != 2 {
		t.Fatalf("comparison = %#v, want two explicit differences", comparison)
	}
	results := map[model.PaymentReconciliationResult]int{}
	for _, item := range comparison.Items {
		results[item.Result]++
	}
	if results[model.PaymentReconciliationLocalOrderNotFound] != 1 || results[model.PaymentReconciliationAmountMismatch] != 1 {
		t.Fatalf("difference results = %#v", results)
	}

	missing, err := CompareReconciliation(context.Background(), deps, "run", "test", time.Now(),
		[]BillRecord{{MerchantOrderNo: "merchant", ProviderTradeNo: "trade", AmountFen: 4900, Currency: "CNY"}},
		[]model.PaymentOrder{*credited})
	if err != nil {
		t.Fatal(err)
	}
	if missing.Matched != 1 || missing.Failed != 0 {
		t.Fatalf("credited order without a bill record = %#v", missing)
	}
}

func TestReconciliationFlagsUnclassifiedDifference(t *testing.T) {
	comparison := Comparison{Items: []model.PaymentReconciliationItem{{Result: ""}}}
	if err := validateComparison(comparison); !errors.Is(err, ErrReconciliationUnbalanced) {
		t.Fatalf("unclassified item error = %v, want ErrReconciliationUnbalanced", err)
	}
	comparison = Comparison{Items: []model.PaymentReconciliationItem{{Result: model.PaymentReconciliationMatched}}}
	if err := validateComparison(comparison); !errors.Is(err, ErrReconciliationUnbalanced) {
		t.Fatalf("uncounted item error = %v, want ErrReconciliationUnbalanced", err)
	}
}

func TestIdempotentReplayRejectsDifferentProduct(t *testing.T) {
	existing := paidOrder()
	if err := CheckIdempotentReplay(existing, "other-product", "test", ""); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("product change error = %v, want ErrIdempotencyConflict", err)
	}
	if err := CheckIdempotentReplay(existing, existing.ProductID, "test", ""); err != nil {
		t.Fatalf("server-selected method replay: %v", err)
	}
}
