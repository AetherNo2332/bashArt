package payment

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

type applicationStoreProbe struct {
	StoreTxPort
	replay *model.PaymentOrder
	err    error
}

func (s *applicationStoreProbe) PaymentOrderByIdempotency(string, string) (*model.PaymentOrder, error) {
	return s.replay, s.err
}

func applicationProbeDeps(store StoreTxPort) AppDeps {
	return AppDeps{Store: store,
		RequireAdmin: func(actor *model.User) error {
			if actor == nil || actor.Role != model.UserRoleAdmin {
				return errors.New("denied")
			}
			return nil
		},
		AppendAudit:    func(*model.User, AuditRecord) error { return nil },
		CreditsEnabled: func() (bool, error) { return true, nil }, RequireCredits: func() error { return nil },
		Encrypt: func(s string) (string, error) { return s, nil }, Decrypt: func(s string) (string, error) { return s, nil },
		PluginState: func(string) (bool, error) { return true, nil }, PluginManifest: func(string) (json.RawMessage, bool) { return nil, false },
		AfterStorageGranted: func(*model.PaymentOrder) {}, ReferralCommission: func(*model.PaymentOrder) {},
		StartWorker: func(func(context.Context)) bool { return true },
	}
}
func TestApplicationConstructorRejectsMissingDependencies(t *testing.T) {
	if _, err := NewAppService(AppDeps{}); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("missing deps: %v", err)
	}
	var typedNil *applicationStoreProbe
	if _, err := NewAppService(applicationProbeDeps(typedNil)); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("typed nil store: %v", err)
	}
	var app *AppService
	if err := app.AcceptPaymentNotification(context.Background(), "x", "y", nil, nil); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("nil receiver: %v", err)
	}
}
func TestApplicationIdempotentReplayPrecedesProductAndProviderEffects(t *testing.T) {
	original := &model.PaymentOrder{ID: "existing", ProductID: "product", ProviderID: "provider", PaymentMethod: "wxpay"}
	app, err := NewAppService(applicationProbeDeps(&applicationStoreProbe{replay: original}))
	if err != nil {
		t.Fatal(err)
	}
	// Embedded unimplemented methods panic if replay accidentally re-enters creation.
	view, err := app.CreatePaymentOrder(context.Background(), &model.User{ID: "user"}, CreatePaymentOrderRequest{ProductID: "product", ProviderID: "provider", Method: "wxpay", IdempotencyKey: "key"})
	if err != nil || view.ID != "existing" {
		t.Fatalf("replay: %#v %v", view, err)
	}
	_, err = app.CreatePaymentOrder(context.Background(), &model.User{ID: "user"}, CreatePaymentOrderRequest{ProductID: "other", ProviderID: "provider", IdempotencyKey: "key"})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflicting replay: %v", err)
	}
}
func TestApplicationRegistrySwapAndWorkerStartup(t *testing.T) {
	starts := 0
	deps := applicationProbeDeps(&applicationStoreProbe{})
	deps.StartWorker = func(func(context.Context)) bool { starts++; return true }
	app, err := NewAppService(deps)
	if err != nil {
		t.Fatal(err)
	}
	if starts != 0 {
		t.Fatal("constructor started workers")
	}
	app.StartWorkers()
	app.StartWorkers()
	if starts != 3 {
		t.Fatalf("worker starts=%d", starts)
	}
	registry, err := NewRegistry(&fakeProvider{descriptor: Descriptor{ID: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 100; n++ {
				app.SetRegistry(registry)
				app.RegistrySnapshot().Get("test")
				app.SetRegistry(nil)
			}
		}()
	}
	wg.Wait()
	app.SetRegistry(nil)
	if _, ok := app.RegistrySnapshot().Get("test"); ok {
		t.Fatal("nil registry did not fail closed")
	}
}
func TestApplicationPostCommitHooksRetainReplaySemantics(t *testing.T) {
	store := newFakeStore()
	store.addOrder(&model.PaymentOrder{ID: "id", ProviderID: "provider", MerchantOrderNo: "merchant", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 25})
	storage, referral := 0, 0
	hooks := CreditHooks{AfterStorageGranted: func(order *model.PaymentOrder) {
		if order.Status != model.PaymentOrderCredited {
			t.Fatal("hook before credit")
		}
		storage++
	}, ReferralCommission: func(*model.PaymentOrder) { referral++ }}
	for i := 0; i < 2; i++ {
		_, _, err := ApplyResult(store, hooks, "provider", Result{MerchantOrderNo: "merchant", Paid: true, AmountFen: 100, Currency: "CNY", ProviderTradeNo: "trade", PaidAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
	}
	if store.credits != 25 || storage != 1 || referral != 2 {
		t.Fatalf("credit=%d storage=%d referral=%d", store.credits, storage, referral)
	}
}
