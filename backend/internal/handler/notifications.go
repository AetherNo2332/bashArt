package handler

import (
	"net/http"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"

	"github.com/gin-gonic/gin"
)

func RegisterNotificationRoutes(r *gin.RouterGroup, ports NotificationPorts) {
	registerNotificationVerificationRoutes(r, ports)
	registerNotificationAdminRoutes(r, ports)
}

func registerNotificationVerificationRoutes(r *gin.RouterGroup, ports NotificationPorts) {
	r.POST("/auth/verification", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req auth.VerificationRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		policy, available := loadRuntimePolicy(c, ports.Runtime)
		if !available || !enforceRateLimit(c, "verification-send:"+c.ClientIP(), policy.Request.EmailCodePerHour, time.Hour) {
			return
		}
		var actor *model.User
		if req.Purpose == "bind" {
			var err error
			actor, err = currentUser(c, ports.Identity)
			if err != nil {
				failService(c, err)
				return
			}
			if !enforceRateLimit(c, "verification-bind:"+actor.ID, 10, time.Hour) {
				return
			}
		}
		result, err := ports.Verification.StartVerification(c.Request.Context(), actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/auth/verification/login", rejectedLoginAudit(ports.Identity, "verification"), func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req auth.VerificationConfirm
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		if !enforceRateLimit(c, "verification-login:"+c.ClientIP(), 30, time.Hour) {
			return
		}
		req.LoginContext = loginRequestContext(c)
		c.Set("login_audit_handled", true)
		result, err := ports.Verification.LoginVerification(req)
		if err != nil {
			failService(c, err)
			return
		}
		setSessionCookie(c, result.Session, result.MaxAgeSecs)
		ok(c, gin.H{"user": result.User})
	})
	r.POST("/auth/verification/bind", func(c *gin.Context) {
		actor, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req auth.VerificationConfirm
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		if !enforceRateLimit(c, "verification-bind-confirm:"+actor.ID, 30, time.Hour) {
			return
		}
		result, err := ports.Verification.BindVerification(actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"user": result})
	})
}

func registerNotificationAdminRoutes(r *gin.RouterGroup, ports NotificationPorts) {
	admin := r.Group("/admin")
	admin.Use(func(c *gin.Context) {
		actor, err := currentUser(c, ports.Identity)
		if err == nil {
			err = ports.Identity.RequireAdmin(actor)
		}
		if err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Set("notificationActor", actor)
		c.Next()
	})
	registerNotificationPolicyRoutes(admin, ports.Verification)
	registerNotificationSMSRoutes(admin, ports.SMS)
}

func notificationActor(c *gin.Context) *model.User {
	return c.MustGet("notificationActor").(*model.User)
}

func registerNotificationPolicyRoutes(admin *gin.RouterGroup, verification VerificationPort) {
	admin.GET("/settings/auth-policy", func(c *gin.Context) {
		result, err := verification.AdminVerificationPolicy(notificationActor(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin.PUT("/settings/auth-policy", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req auth.VerificationPolicy
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		result, err := verification.UpdateVerificationPolicy(notificationActor(c), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}

func registerNotificationSMSRoutes(admin *gin.RouterGroup, channels SMSChannelPort) {
	admin.GET("/sms/channels", func(c *gin.Context) {
		result, err := channels.Channels(notificationActor(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	save := func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		var req sms.ChannelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		result, err := channels.SaveChannel(notificationActor(c), c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}
	admin.POST("/sms/channels", save)
	admin.PUT("/sms/channels/:id", save)
	admin.DELETE("/sms/channels/:id", func(c *gin.Context) {
		if err := channels.DeleteChannel(notificationActor(c), c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": true})
	})
	admin.POST("/sms/channels/:id/test", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
		var req struct {
			Phone   string `json:"phone"`
			Purpose string `json:"purpose"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		if !enforceRateLimit(c, "sms-test:"+notificationActor(c).ID, 5, time.Hour) {
			return
		}
		result, err := channels.TestChannel(notificationActor(c), c.Request.Context(), c.Param("id"), req.Purpose, req.Phone)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin.GET("/sms/records", func(c *gin.Context) {
		page, size, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, 400, err)
			return
		}
		result, err := channels.Records(notificationActor(c), c.Query("channelId"), c.Query("state"), page, size)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
