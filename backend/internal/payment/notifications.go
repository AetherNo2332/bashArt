package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// NotificationDeps wires verified callback ingestion to its adapters.
type NotificationDeps struct {
	Provider func(providerID string) (Provider, bool)
	Store    NotificationStore
	Decrypt  func(*model.PaymentProviderConfig) (Config, error)
	Encrypt  func(string) (string, error)
	Hooks    CreditHooks
	NewID    func() string
	Now      func() time.Time
}

// AcceptNotification verifies a provider callback, pins it to the order's
// configuration version, stores a durable deduplicated inbox row and tries to
// credit once inline. The worker retries the inbox row when the credit
// transaction cannot complete now.
func AcceptNotification(ctx context.Context, deps NotificationDeps, providerID, configID string, headers http.Header, rawBody []byte) error {
	provider, ok := deps.Provider(providerID)
	if !ok {
		return validation(ErrUnknownProvider, kernel.BadAuthRequest("未知支付通知渠道"))
	}
	config, err := deps.Store.PaymentProviderConfig(configID)
	if err != nil || config.ProviderID != providerID {
		return validation(ErrProviderConfigMissing, kernel.BadAuthRequest("支付通知配置版本不存在"))
	}
	values, err := deps.Decrypt(config)
	if err != nil {
		return err
	}
	notification, err := provider.VerifyNotification(ctx, values, headers, rawBody)
	if err != nil {
		return validation(ErrSignatureRejected, kernel.BadAuthRequest("支付通知验签失败"))
	}
	order, err := deps.Store.PaymentOrderByMerchant(providerID, notification.MerchantOrderNo)
	if err != nil || order.ProviderConfigID != config.ID {
		return validation(ErrNotificationOrderMissing, kernel.BadAuthRequest("支付通知订单不存在或配置版本不匹配"))
	}
	inbox, err := verifiedInbox(deps, providerID, config.ID, order, notification, rawBody)
	if err != nil {
		return err
	}
	created, err := deps.Store.SaveVerifiedPaymentNotification(inbox)
	if err != nil || !created {
		return err
	}
	if err := ProcessNotification(deps.Store, deps.Hooks, inbox); err != nil {
		_ = deps.Store.RetryPaymentNotification(inbox.ID, SafeErrorCode(err), deps.Now().Add(5*time.Second))
	}
	return nil
}

func verifiedInbox(deps NotificationDeps, providerID, configID string, order *model.PaymentOrder, notification Notification, rawBody []byte) (*model.PaymentNotification, error) {
	normalized, err := json.Marshal(notification.Result)
	if err != nil {
		return nil, err
	}
	payloadCipher, err := deps.Encrypt(string(rawBody))
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(rawBody)
	return &model.PaymentNotification{
		ID: deps.NewID(), ProviderID: providerID, ProviderEventID: kernel.TruncateRunes(notification.EventID, 160),
		ProviderConfigID: configID, MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: hex.EncodeToString(digest[:]), PayloadCipher: payloadCipher, NormalizedJSON: string(normalized),
		Status: model.PaymentNotificationPending, NextAttemptAt: deps.Now(),
	}, nil
}

// ProcessNotification credits one durably stored notification. Only a paid
// result may complete the inbox row; anything else keeps the row retryable.
func ProcessNotification(store NotificationStore, hooks CreditHooks, notification *model.PaymentNotification) error {
	if notification == nil {
		return errors.New("支付通知不存在")
	}
	var result Result
	if err := json.Unmarshal([]byte(notification.NormalizedJSON), &result); err != nil {
		return err
	}
	if !result.Paid {
		return ErrNotificationNotPaid
	}
	if _, _, err := ApplyResult(store, hooks, notification.ProviderID, result); err != nil {
		return err
	}
	return store.CompletePaymentNotification(notification.ID)
}

// SafeErrorCode is the diagnostic stored with retried payment work. Provider
// codes are safe to keep; other errors are reduced to their concrete type so
// no credentials or payload text leaks into the database.
func SafeErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var providerErr *ProviderError
	if errors.As(err, &providerErr) && providerErr.Code != "" {
		return kernel.TruncateRunes(providerErr.Code, 1000)
	}
	return kernel.TruncateRunes(fmt.Sprintf("%T", err), 1000)
}

// SafeReconciliationError keeps provider codes and admin-actionable parser
// errors for reconciliation runs, whose readers are administrators only.
func SafeReconciliationError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrTradeBillNotFound) {
		return "TRADE_BILL_NOT_FOUND"
	}
	var providerErr *ProviderError
	if errors.As(err, &providerErr) && providerErr.Code != "" {
		return kernel.TruncateRunes(providerErr.Code, 1000)
	}
	return kernel.TruncateRunes(err.Error(), 1000)
}
