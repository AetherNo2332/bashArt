package payment

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"yingce/backend/internal/model"

	"yingce/backend/internal/kernel"
)

func (s *AppService) CreatePaymentOrder(ctx context.Context, actor *model.User, request CreatePaymentOrderRequest) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" {
		return nil, kernel.BadAuthRequest("支付幂等标识不能为空")
	}
	if len(idempotencyKey) > 120 {
		return nil, kernel.BadAuthRequest("支付幂等标识过长")
	}
	productID := strings.TrimSpace(request.ProductID)
	providerID := strings.TrimSpace(request.ProviderID)
	requestedMethod := strings.ToLower(strings.TrimSpace(request.Method))
	if existing, err := s.store.PaymentOrderByIdempotency(actor.ID, idempotencyKey); err == nil {
		if err := CheckIdempotentReplay(existing, productID, providerID, requestedMethod); err != nil {
			return nil, err
		}
		result := paymentOrderView(*existing)
		return &result, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	order, provider, values, err := s.preparePaymentOrder(actor.ID, productID, providerID, idempotencyKey, requestedMethod)
	if err != nil {
		return nil, err
	}
	order, created, err := s.store.CreatePaymentOrderWithProductReservation(order)
	if errors.Is(err, ErrTopupUnavailable) {
		return nil, kernel.NewAppError(http.StatusConflict, "充值商品当前不可购买")
	}
	if err != nil {
		return nil, err
	}
	if !created {
		view := paymentOrderView(*order)
		return &view, nil
	}
	checkout, err := provider.CreateOrder(ctx, values, CreateRequestFor(order, order.ProductName, values, order.ProviderConfigID))
	if err != nil {
		_ = s.store.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, kernel.WrapAppError(http.StatusBadGateway, "支付渠道下单失败，请稍后重试", err)
	}
	if err := s.store.SetPaymentOrderCheckout(order.ID, checkout.Mode, checkout.Value, checkout.ExpiresAt); err != nil {
		_ = s.store.SetPaymentOrderCreateFailure(order.ID, safePaymentError(err))
		return nil, err
	}
	order, err = s.store.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	result := paymentOrderView(*order)
	return &result, nil
}

func (s *AppService) PaymentOrder(actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	order, err := s.store.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *AppService) PaymentCheckout(actor *model.User, id string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	if actor == nil {
		return "", kernel.Unauthorized("请先登录")
	}
	order, err := s.store.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return "", err
	}
	return CheckoutRedirect(order, time.Now())
}

func (s *AppService) RefreshPaymentCheckout(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	order, err := s.store.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if err := CheckoutRefreshable(order, time.Now()); err != nil {
		return nil, err
	}
	runtime, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		return nil, err
	}
	providerResult, queryErr := runtime.Provider.QueryOrder(ctx, runtime.Values, QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if strings.TrimSpace(providerResult.MerchantOrderNo) != order.MerchantOrderNo {
			return nil, s.mapPaymentError(ErrEvidenceMismatch)
		}
		_ = s.store.RecordPaymentQuery(order.ID, providerResult.ProviderStatus)
		updated, _, applyErr := s.applyPaymentResult(order.ProviderID, providerResult)
		if applyErr != nil {
			return nil, applyErr
		}
		if providerResult.Paid || providerResult.Closed {
			view := paymentOrderView(*updated)
			return &view, nil
		}
	} else if !errors.Is(queryErr, ErrOrderNotFound) {
		return nil, kernel.WrapAppError(http.StatusBadGateway, "刷新支付收银台前查单失败，请稍后重试", queryErr)
	}
	checkout, err := runtime.Provider.CreateOrder(ctx, runtime.Values, CreateRequestFor(order, order.ProductName, runtime.Values, runtime.Config.ID))
	if err != nil {
		return nil, kernel.WrapAppError(http.StatusBadGateway, "刷新支付收银台失败，请稍后重试", err)
	}
	if err := s.store.SetPaymentOrderCheckout(order.ID, checkout.Mode, checkout.Value, checkout.ExpiresAt); err != nil {
		return nil, err
	}
	order, err = s.store.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *AppService) QueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	order, err := s.store.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if order.LastQueriedAt != nil && time.Since(*order.LastQueriedAt) < 2*time.Second {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.queryPaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.store.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *AppService) ClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	order, err := s.store.PaymentOrderForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.closePaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.store.PaymentOrder(order.ID)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *AppService) AcceptPaymentNotification(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error {
	if err := s.ready(); err != nil {
		return err
	}
	return AcceptNotification(ctx, NotificationDeps{
		Provider: func(id string) (Provider, bool) { return s.RegistrySnapshot().Get(id) },
		Store:    s.paymentNotificationStore(),
		Decrypt:  s.decryptPaymentConfig,
		Encrypt:  s.deps.Encrypt,
		Hooks:    s.paymentCreditHooks(),
		NewID:    kernel.NewID,
		Now:      time.Now,
	}, providerID, configID, headers, rawBody)
}

func paymentOrderView(order model.PaymentOrder) PaymentOrderView {
	providerTradeNo := ""
	if order.ProviderTradeNo != nil {
		providerTradeNo = *order.ProviderTradeNo
	}
	checkout := PaymentCheckoutView{Mode: order.CheckoutMode, ExpiresAt: order.CheckoutExpiresAt}
	if order.Status == model.PaymentOrderPending && order.ExpiresAt.After(time.Now()) {
		if order.CheckoutMode == "qr_code" {
			checkout.Value = order.CheckoutValue
		} else if order.CheckoutMode == "redirect" {
			checkout.URL = "/api/payments/orders/" + url.PathEscape(order.ID) + "/checkout"
		}
	}
	return PaymentOrderView{
		ID: order.ID, UserID: order.UserID, MerchantOrderNo: order.MerchantOrderNo, ProductID: order.ProductID, ProductName: order.ProductName,
		ProductKind: ProductKind(order.ProductKind), StorageBytes: order.StorageBytes, StorageDurationDays: order.StorageDurationDays,
		ProviderID: order.ProviderID, PaymentMethod: order.PaymentMethod, AmountFen: order.AmountFen, Currency: order.Currency,
		ChargeAmountFen: order.ChargeAmountFen, ChargeCurrency: order.ChargeCurrency, ExchangeRate: FormatRate(order.ExchangeRateMicros),
		CreditsMicrocredits: order.CreditsMicrocredits, Status: order.Status, ProviderStatus: order.ProviderStatus,
		ProviderTradeNo: providerTradeNo, Checkout: checkout, ExpiresAt: order.ExpiresAt,
		ProviderPaidAt: order.ProviderPaidAt, CreditedAt: order.CreditedAt, ClosedAt: order.ClosedAt,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	}
}

func (s *AppService) AdminPaymentOrderPage(actor *model.User, query PaymentOrderQuery, page, limit int) (*AdminPaymentOrderPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	filter, err := query.filter()
	if err != nil {
		return nil, err
	}
	orders, total, err := s.store.AdminPaymentOrders(filter, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, 0, len(orders))
	for _, order := range orders {
		userIDs = append(userIDs, order.UserID)
	}
	users, err := s.store.UsersByIDs(userIDs)
	if err != nil {
		return nil, err
	}
	views := make([]AdminPaymentOrderView, 0, len(orders))
	for _, order := range orders {
		view := AdminPaymentOrderView{PaymentOrderView: paymentOrderView(order)}
		if user, ok := users[order.UserID]; ok {
			view.User = &AdminPaymentOrderUser{ID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Email: user.Email}
		}
		views = append(views, view)
	}
	return &AdminPaymentOrderPage{Orders: views, Total: total, Page: page, Limit: limit}, nil
}

func (s *AppService) AdminQueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	order, err := s.store.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.queryPaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.store.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}

func (s *AppService) AdminClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*PaymentOrderView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	order, err := s.store.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status == model.PaymentOrderCredited || order.Status == model.PaymentOrderClosed {
		view := paymentOrderView(*order)
		return &view, nil
	}
	if err := s.closePaymentOrder(ctx, order); err != nil {
		return nil, err
	}
	order, err = s.store.PaymentOrder(id)
	if err != nil {
		return nil, err
	}
	view := paymentOrderView(*order)
	return &view, nil
}
