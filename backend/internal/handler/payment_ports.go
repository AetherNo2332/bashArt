package handler

import (
	"context"
	"github.com/gin-gonic/gin"
	"net/http"
	"reflect"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
)

// PaymentPort is the HTTP consumer contract; identity stays a separate port.
type PaymentPort interface {
	AdminPaymentOrdersCSV(ctx context.Context, actor *model.User, query payment.PaymentOrderQuery) ([]byte, error)
	AdminPaymentReconciliationsCSV(ctx context.Context, actor *model.User, query payment.PaymentReconciliationQuery) ([]byte, error)
	AdminPaymentReconciliationItemsCSV(ctx context.Context, actor *model.User, runID, result string) ([]byte, error)
	CreatePaymentOrder(ctx context.Context, actor *model.User, request payment.CreatePaymentOrderRequest) (*payment.PaymentOrderView, error)
	PaymentOrder(actor *model.User, id string) (*payment.PaymentOrderView, error)
	PaymentCheckout(actor *model.User, id string) (string, error)
	RefreshPaymentCheckout(ctx context.Context, actor *model.User, id string) (*payment.PaymentOrderView, error)
	QueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*payment.PaymentOrderView, error)
	ClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*payment.PaymentOrderView, error)
	AcceptPaymentNotification(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error
	AdminPaymentOrderPage(actor *model.User, query payment.PaymentOrderQuery, page, limit int) (*payment.AdminPaymentOrderPage, error)
	AdminQueryPaymentOrder(ctx context.Context, actor *model.User, id string) (*payment.PaymentOrderView, error)
	AdminClosePaymentOrder(ctx context.Context, actor *model.User, id string) (*payment.PaymentOrderView, error)
	TopupProducts(actor *model.User) ([]model.TopupProduct, error)
	AdminTopupProducts(actor *model.User) ([]model.TopupProduct, error)
	CreateTopupProduct(actor *model.User, request payment.TopupProductRequest) (*model.TopupProduct, error)
	UpdateTopupProduct(actor *model.User, id string, request payment.TopupProductRequest) (*model.TopupProduct, error)
	PaymentNotificationResponse(providerID string, success bool) (int, string, string)
	PaymentNotificationFailureResponse(providerID string, status int) (int, string, string)
	PaymentProviders(actor *model.User) ([]payment.PaymentProviderView, error)
	AdminPaymentProviders(actor *model.User) ([]payment.AdminPaymentProviderView, error)
	UpdatePaymentProviderConfig(actor *model.User, providerID string, request payment.UpdatePaymentProviderConfigRequest) (*payment.AdminPaymentProviderView, error)
	RunPaymentReconciliation(ctx context.Context, actor *model.User, request payment.RunPaymentReconciliationRequest) (*model.PaymentReconciliationRun, error)
	AdminPaymentReconciliationPage(actor *model.User, query payment.PaymentReconciliationQuery, page, limit int) (*payment.AdminPaymentReconciliationPage, error)
	AdminPaymentReconciliationItems(actor *model.User, runID, result string, page, limit int) (*payment.AdminPaymentReconciliationItemPage, error)
	AdminPaymentSettings(actor *model.User) (payment.PaymentSettings, error)
	PublicPaymentSettings(actor *model.User) (payment.PaymentSettings, error)
	UpdatePaymentSettings(actor *model.User, req payment.PaymentSettings) (payment.PaymentSettings, error)
}

var _ PaymentPort = (*payment.AppService)(nil)

type PaymentPorts struct {
	Identity CurrentUserReader
	Payments PaymentPort
}

func paymentPortsReady(c *gin.Context, ports PaymentPorts) bool {
	if paymentPortNil(ports.Identity) || paymentPortNil(ports.Payments) {
		fail(c, http.StatusServiceUnavailable, payment.ErrStoreUnavailable)
		return false
	}
	return true
}
func paymentPortNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}
