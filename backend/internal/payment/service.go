package payment

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// MaxActiveOrdersPerUser is the cap of unpaid orders a user may hold.
const MaxActiveOrdersPerUser = 5

// ProviderState is the resolved enablement of a provider for order creation.
type ProviderState struct {
	Enabled    bool
	Configured bool
	Config     *model.PaymentProviderConfig
}

// OrderDeps wires the order-creation rules to their adapters.
type OrderDeps struct {
	Product               func(productID string) (*model.TopupProduct, error)
	RequireCreditsFeature func() error
	Provider              func(providerID string) (Provider, bool)
	ProviderState         func(descriptor Descriptor) (ProviderState, error)
	DecryptConfig         func(*model.PaymentProviderConfig) (Config, error)
	ProviderOptions       func(providerID string, values Config) (ProviderOptions, error)
	RateMicros            func() (int64, error)
	ActiveOrders          func(userID string) (int64, error)
	NewID                 func() string
	Now                   func() time.Time
}

// OrderInput is the client request normalized by the handler.
type OrderInput struct {
	UserID          string
	ProductID       string
	ProviderID      string
	IdempotencyKey  string
	RequestedMethod string
}

// CheckIdempotentReplay rejects a reused idempotency key that points at a
// different product, provider or explicitly requested method. An empty method
// is server-selected, so retries are not conflicts.
func CheckIdempotentReplay(existing *model.PaymentOrder, productID, providerID, requestedMethod string) error {
	if existing == nil {
		return nil
	}
	if existing.ProductID != productID || existing.ProviderID != providerID || (requestedMethod != "" && existing.PaymentMethod != requestedMethod) {
		return validation(ErrIdempotencyConflict, kernel.NewAppError(http.StatusConflict, "支付幂等标识已用于不同的商品或支付渠道"))
	}
	return nil
}

// PrepareOrder validates the product, provider, currency and user limits and
// returns the unsaved order snapshot together with its provider runtime.
func PrepareOrder(deps OrderDeps, input OrderInput) (*model.PaymentOrder, Provider, Config, error) {
	product, err := prepareOrderProduct(deps, input.ProductID)
	if err != nil {
		return nil, nil, nil, err
	}
	provider, config, values, err := prepareOrderProvider(deps, input.ProviderID)
	if err != nil {
		return nil, nil, nil, err
	}
	options, err := deps.ProviderOptions(provider.Descriptor().ID, values)
	if err != nil {
		return nil, nil, nil, err
	}
	method, err := ResolveMethod(options.Methods, input.RequestedMethod)
	if err != nil {
		return nil, nil, nil, err
	}
	chargeAmount, appliedRate, err := prepareOrderCharge(deps, product, options.SettlementCurrency)
	if err != nil {
		return nil, nil, nil, err
	}
	activeCount, err := deps.ActiveOrders(input.UserID)
	if err != nil {
		return nil, nil, nil, err
	}
	if activeCount >= MaxActiveOrdersPerUser {
		return nil, nil, nil, validation(ErrTooManyActiveOrders, kernel.NewAppError(http.StatusConflict, "未支付订单过多，请先完成或关闭已有订单"))
	}
	descriptor := provider.Descriptor()
	order := &model.PaymentOrder{
		ID: deps.NewID(), UserID: input.UserID, IdempotencyKey: input.IdempotencyKey, MerchantOrderNo: deps.NewID(),
		ProductID: product.ID, ProductName: product.Name, ProductKind: ProductKind(product.Kind),
		StorageBytes: product.StorageBytes, StorageDurationDays: product.StorageDurationDays, ProviderID: descriptor.ID,
		PluginID: descriptor.PluginID, PluginVersion: descriptor.PluginVersion, ProviderConfigID: config.ID, ProviderConfigVersion: config.Version,
		AmountFen: product.AmountFen, Currency: firstNonEmptyString(product.Currency, model.PriceCurrencyCNY), CreditsMicrocredits: product.CreditsMicrocredits,
		ChargeAmountFen: chargeAmount, ChargeCurrency: options.SettlementCurrency, ExchangeRateMicros: appliedRate, PaymentMethod: method,
		Status: model.PaymentOrderCreated, CheckoutMode: descriptor.CheckoutMode,
		ExpiresAt: deps.Now().Add(time.Duration(config.CloseAfterMinutes) * time.Minute),
	}
	return order, provider, values, nil
}

func prepareOrderProduct(deps OrderDeps, productID string) (*model.TopupProduct, error) {
	product, err := deps.Product(productID)
	if err != nil || !product.Enabled {
		return nil, validation(ErrProductUnavailable, kernel.BadAuthRequest("充值商品不存在或已停用"))
	}
	// 积分功能关闭时积分商品不可购买；存储空间商品不依赖积分功能。
	if ProductKind(product.Kind) == model.TopupProductKindCredits {
		if err := deps.RequireCreditsFeature(); err != nil {
			return nil, err
		}
	}
	return product, nil
}

func prepareOrderProvider(deps OrderDeps, providerID string) (Provider, *model.PaymentProviderConfig, Config, error) {
	provider, ok := deps.Provider(providerID)
	if !ok {
		return nil, nil, nil, validation(ErrUnknownProvider, kernel.BadAuthRequest("未知支付渠道"))
	}
	state, err := deps.ProviderState(provider.Descriptor())
	if err != nil {
		return nil, nil, nil, err
	}
	if !state.Enabled || !state.Configured || state.Config == nil {
		return nil, nil, nil, validation(ErrProviderNotEnabled, kernel.Forbidden("支付渠道未启用或尚未配置"))
	}
	values, err := deps.DecryptConfig(state.Config)
	if err != nil {
		return nil, nil, nil, err
	}
	return provider, state.Config, values, nil
}

func prepareOrderCharge(deps OrderDeps, product *model.TopupProduct, settlementCurrency string) (int64, int64, error) {
	productCurrency := firstNonEmptyString(product.Currency, model.PriceCurrencyCNY)
	rateMicros := int64(0)
	var err error
	if productCurrency != settlementCurrency {
		if rateMicros, err = deps.RateMicros(); err != nil {
			return 0, 0, err
		}
	}
	return ConvertAmount(product.AmountFen, productCurrency, settlementCurrency, rateMicros)
}

// ResolveMethod validates the requested method against the provider's enabled
// methods. A single enabled method is selected automatically; a provider
// without declared methods must leave the field empty so the plugin can use its
// own default.
func ResolveMethod(methods []Method, requested string) (string, error) {
	if len(methods) == 0 {
		if requested != "" {
			return "", validation(ErrPaymentMethodUnavailable, kernel.BadAuthRequest("该支付渠道不支持选择支付方式"))
		}
		return "", nil
	}
	if requested == "" {
		if len(methods) == 1 {
			return methods[0].ID, nil
		}
		return "", validation(ErrPaymentMethodUnavailable, kernel.BadAuthRequest("请选择支付方式"))
	}
	for _, method := range methods {
		if method.ID == requested {
			return requested, nil
		}
	}
	return "", validation(ErrPaymentMethodUnavailable, kernel.BadAuthRequest("所选支付方式不可用，请刷新后重试"))
}

// CreateRequestFor assembles the provider order request from the order
// snapshot. The first checkout and a rebuilt checkout share it so amount,
// currency and method cannot drift.
func CreateRequestFor(order *model.PaymentOrder, description string, values Config, configID string) CreateRequest {
	baseURL := strings.TrimRight(values["publicBaseUrl"], "/")
	return CreateRequest{
		MerchantOrderNo: order.MerchantOrderNo, Description: description, AmountFen: order.ChargeAmountFen,
		Currency: order.ChargeCurrency, Method: order.PaymentMethod, ExpiresAt: order.ExpiresAt,
		NotifyURL: baseURL + "/api/payments/notify/" + url.PathEscape(order.ProviderID) + "/" + url.PathEscape(configID),
		ReturnURL: baseURL + "/api/payments/return/" + url.PathEscape(order.ProviderID) + "?orderId=" + url.QueryEscape(order.ID),
	}
}

// CheckoutRedirect returns the stored redirect target when the order can still
// be paid. Any other status or an expired checkout is rejected.
func CheckoutRedirect(order *model.PaymentOrder, now time.Time) (string, error) {
	payable := order.Status == model.PaymentOrderPending && order.CheckoutMode == "redirect" &&
		strings.TrimSpace(order.CheckoutValue) != "" && order.ExpiresAt.After(now)
	if !payable {
		return "", validation(ErrOrderNotPayable, kernel.BadAuthRequest("支付订单当前不能跳转收银台"))
	}
	return order.CheckoutValue, nil
}

// CheckoutRefreshable reports whether a checkout may be rebuilt. Only pending
// or create-failed orders with a QR/redirect mode and a live expiry qualify.
func CheckoutRefreshable(order *model.PaymentOrder, now time.Time) error {
	mode := order.CheckoutMode == "qr_code" || order.CheckoutMode == "redirect"
	status := order.Status == model.PaymentOrderPending || order.Status == model.PaymentOrderCreateFailed
	if !mode || !status || !order.ExpiresAt.After(now) {
		return validation(ErrOrderNotPayable, kernel.BadAuthRequest("支付订单当前不能刷新收银台"))
	}
	return nil
}

// CheckOrderConfig verifies that a resolved provider configuration version is
// the one pinned by the order.
func CheckOrderConfig(order *model.PaymentOrder, config *model.PaymentProviderConfig) error {
	if config.ProviderID != order.ProviderID || config.PluginID != order.PluginID ||
		(config.PluginVersion != "" && order.PluginVersion != "" && config.PluginVersion != order.PluginVersion) ||
		config.Version != order.ProviderConfigVersion {
		return ErrOrderStateConflict
	}
	return nil
}

// QueryDeps wires order querying to persistence and downstream credit hooks.
type QueryDeps struct {
	Runtime Runtime
	Store   ResultStore
	Hooks   CreditHooks
}

// QueryAndApply queries the provider and applies the returned evidence. A
// missing provider order is recorded as NOT_FOUND and is not an error: the
// local order stays pending until it expires.
func QueryAndApply(ctx context.Context, deps QueryDeps, order *model.PaymentOrder) (*model.PaymentOrder, error) {
	result, err := deps.Runtime.Provider.QueryOrder(ctx, deps.Runtime.Values, QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if errors.Is(err, ErrOrderNotFound) {
		_ = deps.Store.RecordPaymentQuery(order.ID, "NOT_FOUND")
		return order, nil
	}
	if err != nil {
		return nil, kernel.WrapAppError(http.StatusBadGateway, "支付渠道查单失败，请稍后重试", err)
	}
	if strings.TrimSpace(result.MerchantOrderNo) != order.MerchantOrderNo {
		return nil, ErrEvidenceMismatch
	}
	_ = deps.Store.RecordPaymentQuery(order.ID, result.ProviderStatus)
	applied, _, err := ApplyResult(deps.Store, deps.Hooks, order.ProviderID, result)
	return applied, err
}

// ApplyResult applies provider evidence idempotently. Paid evidence must match
// the order's charge snapshot; closed evidence closes the order. Duplicate
// paid evidence replays the post-credit hooks because their own uniqueness
// constraints make them idempotent, and it repairs earlier partial failures.
func ApplyResult(store ResultStore, hooks CreditHooks, providerID string, result Result) (*model.PaymentOrder, bool, error) {
	order, err := store.PaymentOrderByMerchant(providerID, result.MerchantOrderNo)
	if err != nil {
		return nil, false, err
	}
	if result.Paid {
		if result.AmountFen != order.ChargeAmountFen || result.Currency != order.ChargeCurrency {
			return nil, false, ErrEvidenceMismatch
		}
		completed, granted, err := store.CompletePaymentOrder(providerID, result.MerchantOrderNo, Evidence{
			ProviderTradeNo: result.ProviderTradeNo, ProviderStatus: result.ProviderStatus,
			AmountFen: result.AmountFen, Currency: result.Currency, PaidAt: result.PaidAt,
		})
		if err == nil && granted {
			hooks.storage(completed)
		}
		if err == nil {
			hooks.referral(completed)
		}
		return completed, granted, err
	}
	if result.Closed {
		if err := store.MarkPaymentOrderClosed(order.ID, result.ProviderStatus); err != nil {
			return nil, false, err
		}
		closed, err := store.PaymentOrder(order.ID)
		return closed, false, err
	}
	return order, false, nil
}

// CloseStore is the persistence port of the close state machine.
type CloseStore interface {
	MarkPaymentOrderClosed(id, providerStatus string) error
	RecordPaymentQuery(id, providerStatus string) error
}

// CloseDeps wires the close state machine to its adapters.
type CloseDeps struct {
	Runtime func(*model.PaymentOrder) (Runtime, error)
	Store   CloseStore
	Apply   func(providerID string, result Result) (*model.PaymentOrder, bool, error)
}

// CloseOrder queries, applies any terminal evidence and only then closes the
// provider order. Any ambiguous provider failure leaves the order open so the
// worker retries instead of silently dropping a payment.
func CloseOrder(ctx context.Context, deps CloseDeps, order *model.PaymentOrder) error {
	runtime, err := deps.Runtime(order)
	if err != nil {
		return err
	}
	queryNotFound, done, err := closeQueryStage(ctx, deps, runtime, order)
	if err != nil || done {
		return err
	}
	closed, closeErr := runtime.Provider.CloseOrder(ctx, runtime.Values, CloseRequest{MerchantOrderNo: order.MerchantOrderNo})
	if closeErr == nil {
		_, err := closeConfirmStage(deps, order, closed)
		return err
	}
	// A payment can complete after the first query and immediately before the
	// close request. Query once more on every close failure so a successful
	// payment is credited instead of being left in a closing retry loop.
	settled, recheckErr := closeRecheckStage(ctx, deps, runtime, order)
	if settled {
		return recheckErr
	}
	if queryNotFound && errors.Is(closeErr, ErrOrderNotFound) && errors.Is(recheckErr, ErrOrderNotFound) {
		return deps.Store.MarkPaymentOrderClosed(order.ID, "NOT_FOUND")
	}
	return kernel.WrapAppError(http.StatusBadGateway, "支付渠道关单失败，请稍后重试", closeErr)
}

func closeQueryStage(ctx context.Context, deps CloseDeps, runtime Runtime, order *model.PaymentOrder) (bool, bool, error) {
	result, err := runtime.Provider.QueryOrder(ctx, runtime.Values, QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err == nil {
		if strings.TrimSpace(result.MerchantOrderNo) != order.MerchantOrderNo {
			return false, true, ErrEvidenceMismatch
		}
		_ = deps.Store.RecordPaymentQuery(order.ID, result.ProviderStatus)
		if _, _, err := deps.Apply(order.ProviderID, result); err != nil {
			return false, true, err
		}
		return false, result.Paid || result.Closed, nil
	}
	if errors.Is(err, ErrOrderNotFound) {
		return true, false, nil
	}
	return false, true, kernel.WrapAppError(http.StatusBadGateway, "关单前查单失败，请稍后重试", err)
}

func closeConfirmStage(deps CloseDeps, order *model.PaymentOrder, closed Result) (bool, error) {
	if closed.MerchantOrderNo == "" {
		closed.MerchantOrderNo = order.MerchantOrderNo
	}
	if strings.TrimSpace(closed.MerchantOrderNo) != order.MerchantOrderNo {
		return true, ErrEvidenceMismatch
	}
	if closed.Paid || closed.Closed {
		_, _, applyErr := deps.Apply(order.ProviderID, closed)
		return true, applyErr
	}
	return true, deps.Store.MarkPaymentOrderClosed(order.ID, closed.ProviderStatus)
}

func closeRecheckStage(ctx context.Context, deps CloseDeps, runtime Runtime, order *model.PaymentOrder) (bool, error) {
	recheck, err := runtime.Provider.QueryOrder(ctx, runtime.Values, QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(recheck.MerchantOrderNo) != order.MerchantOrderNo {
		return true, ErrEvidenceMismatch
	}
	_ = deps.Store.RecordPaymentQuery(order.ID, recheck.ProviderStatus)
	if _, _, applyErr := deps.Apply(order.ProviderID, recheck); applyErr != nil {
		return true, applyErr
	}
	return recheck.Paid || recheck.Closed, nil
}

func firstNonEmptyString(values ...string) string {
	return kernel.FirstNonEmpty(values...)
}
