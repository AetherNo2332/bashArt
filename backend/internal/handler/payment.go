package handler

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/payment"

	"github.com/gin-gonic/gin"
)

const paymentNotificationMaxBytes = 1 << 20

var paymentOrderIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func RegisterPaymentRoutes(r *gin.RouterGroup, ports PaymentPorts) {
	r = r.Group("")
	r.Use(func(c *gin.Context) {
		if !paymentPortsReady(c, ports) {
			c.Abort()
			return
		}
		c.Next()
	})
	registerPaymentCatalogRoutes(r, ports)
	registerPaymentOrderRoutes(r, ports)
	registerPaymentCheckoutRoutes(r, ports)
	registerPaymentCallbackRoutes(r, ports)
	admin := r.Group("/admin/payments")
	registerPaymentSettingsRoutes(r, admin, ports)
	registerAdminPaymentProviderRoutes(admin, ports)
	registerAdminPaymentProductRoutes(admin, ports)
	registerAdminPaymentOrderRoutes(admin, ports)
	registerAdminPaymentReconciliationRoutes(admin, ports)
}

func registerPaymentCatalogRoutes(r *gin.RouterGroup, ports PaymentPorts) {
	r.GET("/payments/providers", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		providers, err := ports.Payments.PaymentProviders(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"providers": providers})
	})
	r.GET("/payments/products", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		products, err := ports.Payments.TopupProducts(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"products": products})
	})
}

func registerPaymentOrderRoutes(r *gin.RouterGroup, ports PaymentPorts) {
	r.POST("/payments/orders", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "payment-order:"+user.ID, 20, time.Hour) {
			return
		}
		var request payment.CreatePaymentOrderRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		order, err := ports.Payments.CreatePaymentOrder(c.Request.Context(), user, request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
	r.GET("/payments/orders/:id", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		order, err := ports.Payments.PaymentOrder(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
	r.POST("/payments/orders/:id/query", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "payment-query:"+user.ID+":"+c.Param("id"), 30, time.Minute) {
			return
		}
		order, err := ports.Payments.QueryPaymentOrder(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
	r.POST("/payments/orders/:id/close", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "payment-close:"+user.ID+":"+c.Param("id"), 10, time.Minute) {
			return
		}
		order, err := ports.Payments.ClosePaymentOrder(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
}

func registerPaymentCheckoutRoutes(r *gin.RouterGroup, ports PaymentPorts) {
	r.GET("/payments/orders/:id/checkout", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		target, err := ports.Payments.PaymentCheckout(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Redirect(http.StatusFound, target)
	})
	r.POST("/payments/orders/:id/checkout/refresh", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "payment-checkout-refresh:"+user.ID+":"+c.Param("id"), 5, time.Hour) {
			return
		}
		order, err := ports.Payments.RefreshPaymentCheckout(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
}

func registerPaymentCallbackRoutes(r *gin.RouterGroup, ports PaymentPorts) {
	// Provider callbacks are intentionally unauthenticated at the application
	// layer. Authenticity is established by the pinned provider config and raw
	// request signature before any durable event is accepted.
	notifyHandler := func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, paymentNotificationMaxBytes)
		rawBody, err := io.ReadAll(c.Request.Body)
		if err != nil {
			writePaymentNotificationFailure(c, ports, c.Param("providerId"), http.StatusBadRequest)
			return
		}
		if len(rawBody) == 0 && c.Request.URL.RawQuery != "" {
			rawBody = []byte(c.Request.URL.RawQuery)
		}
		err = ports.Payments.AcceptPaymentNotification(c.Request.Context(), c.Param("providerId"), c.Param("configId"), c.Request.Header.Clone(), rawBody)
		if err != nil {
			status := http.StatusInternalServerError
			var appErr *kernel.AppError
			if errors.As(err, &appErr) && appErr.Status < http.StatusInternalServerError {
				status = http.StatusBadRequest
			}
			writePaymentNotificationFailure(c, ports, c.Param("providerId"), status)
			return
		}
		status, contentType, body := ports.Payments.PaymentNotificationResponse(c.Param("providerId"), true)
		if body != "" {
			c.Data(status, contentType, []byte(body))
			return
		}
		c.Status(status)
	}

	r.POST("/payments/notify/:providerId/:configId", notifyHandler)
	r.GET("/payments/notify/:providerId/:configId", notifyHandler)
	r.GET("/payments/return/:providerId", func(c *gin.Context) {
		orderID := strings.ToLower(strings.TrimSpace(c.Query("orderId")))
		if !paymentOrderIDPattern.MatchString(orderID) {
			c.Redirect(http.StatusFound, "/wallet?payment=invalid")
			return
		}
		c.Redirect(http.StatusFound, "/wallet?paymentOrder="+url.QueryEscape(orderID))
	})
}

func registerPaymentSettingsRoutes(r, admin *gin.RouterGroup, ports PaymentPorts) {
	r.GET("/payments/settings", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		settings, err := ports.Payments.PublicPaymentSettings(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"settings": settings})
	})
	registerPaymentExportRoutes(admin, ports)
	admin.GET("/settings", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		settings, err := ports.Payments.AdminPaymentSettings(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"settings": settings})
	})
	admin.PUT("/settings", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var request payment.PaymentSettings
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		settings, err := ports.Payments.UpdatePaymentSettings(user, request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"settings": settings})
	})
}

func registerAdminPaymentProviderRoutes(admin *gin.RouterGroup, ports PaymentPorts) {
	admin.GET("/providers", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		providers, err := ports.Payments.AdminPaymentProviders(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"providers": providers})
	})
	admin.PUT("/providers/:id/config", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var request payment.UpdatePaymentProviderConfigRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		provider, err := ports.Payments.UpdatePaymentProviderConfig(user, c.Param("id"), request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"provider": provider})
	})
}

func registerAdminPaymentProductRoutes(admin *gin.RouterGroup, ports PaymentPorts) {
	admin.GET("/products", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		products, err := ports.Payments.AdminTopupProducts(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"products": products})
	})
	admin.POST("/products", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var request payment.TopupProductRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		product, err := ports.Payments.CreateTopupProduct(user, request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"product": product})
	})
	admin.PUT("/products/:id", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var request payment.TopupProductRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		product, err := ports.Payments.UpdateTopupProduct(user, c.Param("id"), request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"product": product})
	})
}

func registerAdminPaymentOrderRoutes(admin *gin.RouterGroup, ports PaymentPorts) {
	admin.GET("/orders", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		page, limit, err := parsePaginationQuery(c, 30)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := ports.Payments.AdminPaymentOrderPage(user, paymentOrderQuery(c), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin.POST("/orders/:id/query", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		order, err := ports.Payments.AdminQueryPaymentOrder(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
	admin.POST("/orders/:id/close", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		order, err := ports.Payments.AdminClosePaymentOrder(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	})
}

func registerAdminPaymentReconciliationRoutes(admin *gin.RouterGroup, ports PaymentPorts) {
	admin.POST("/reconciliations", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var request payment.RunPaymentReconciliationRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		run, err := ports.Payments.RunPaymentReconciliation(c.Request.Context(), user, request)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"run": run})
	})
	admin.GET("/reconciliations", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		page, limit, err := parsePaginationQuery(c, 30)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := ports.Payments.AdminPaymentReconciliationPage(user, paymentReconciliationQuery(c), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin.GET("/reconciliations/:id/items", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		page, limit, err := parsePaginationQuery(c, 50)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := ports.Payments.AdminPaymentReconciliationItems(user, c.Param("id"), c.Query("result"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}

func writePaymentNotificationFailure(c *gin.Context, ports PaymentPorts, providerID string, status int) {
	responseStatus, contentType, body := ports.Payments.PaymentNotificationFailureResponse(providerID, status)
	if body != "" {
		c.Data(responseStatus, contentType, []byte(body))
		return
	}
	c.JSON(responseStatus, gin.H{"code": "FAIL", "message": http.StatusText(responseStatus)})
}
