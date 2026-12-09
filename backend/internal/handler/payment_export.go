package handler

import (
	"net/http"
	"time"

	"yingce/backend/internal/payment"

	"github.com/gin-gonic/gin"
)

func paymentOrderQuery(c *gin.Context) payment.PaymentOrderQuery {
	return payment.PaymentOrderQuery{Status: c.Query("status"), Keyword: c.Query("keyword"), ProviderID: c.Query("providerId"), TimeField: c.Query("timeField"), From: c.Query("from"), To: c.Query("to")}
}

func paymentReconciliationQuery(c *gin.Context) payment.PaymentReconciliationQuery {
	return payment.PaymentReconciliationQuery{ProviderID: c.Query("providerId"), Status: c.Query("status"), From: c.Query("from"), To: c.Query("to")}
}

func registerPaymentExportRoutes(admin *gin.RouterGroup, ports PaymentPorts) {
	for _, spec := range []struct{ path, name string }{
		{"/orders/export.csv", "payment-orders"},
		{"/reconciliations/export.csv", "payment-reconciliations"},
		{"/reconciliations/:id/items/export.csv", "payment-reconciliation-items"},
	} {
		admin.GET(spec.path, func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			user, err := currentUser(c, ports.Identity)
			if err != nil {
				failService(c, err)
				return
			}
			var data []byte
			switch spec.name {
			case "payment-orders":
				data, err = ports.Payments.AdminPaymentOrdersCSV(c.Request.Context(), user, paymentOrderQuery(c))
			case "payment-reconciliations":
				data, err = ports.Payments.AdminPaymentReconciliationsCSV(c.Request.Context(), user, paymentReconciliationQuery(c))
			default:
				data, err = ports.Payments.AdminPaymentReconciliationItemsCSV(c.Request.Context(), user, c.Param("id"), c.Query("result"))
			}
			if err != nil {
				failService(c, err)
				return
			}
			c.Header("Content-Disposition", "attachment; filename="+spec.name+"-"+time.Now().UTC().Format("20060102-150405")+".csv")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
		})
	}
}
