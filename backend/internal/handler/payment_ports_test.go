package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
	"yingce/backend/internal/payment"
)

func TestPaymentRoutesFailClosedWithoutPorts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var app *payment.AppService
	for _, ports := range []PaymentPorts{{}, {Payments: app}} {
		router := gin.New()
		RegisterPaymentRoutes(router.Group("/api"), ports)
		for _, path := range []string{"/api/payments/providers", "/api/payments/notify/provider/config", "/api/admin/payments/orders/export.csv"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			if out.Code != http.StatusServiceUnavailable {
				t.Fatalf("%s: %d %s", path, out.Code, out.Body.String())
			}
		}
	}
}
