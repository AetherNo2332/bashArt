package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

func registerArkPortraitSessionRoutes(r *gin.RouterGroup, ports ArkPorts, runtime RuntimePolicyReader) {
	r.GET("/ark-portraits", arkPortGuard(ports.Overview), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		overview, err := ports.Overview.ArkPortraitOverview(c.Request.Context(), user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, overview)
	})
	r.POST("/ark-portraits/sessions", arkPortGuard(ports.Sessions), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-session:"+user.ID) {
			return
		}
		var req struct {
			Name string `json:"name"`
			Lang string `json:"lang"`
		}
		if !bindArkJSON(c, &req) {
			return
		}
		session, err := ports.Sessions.CreateArkPortraitSession(c.Request.Context(), user, req.Name, req.Lang)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"session": session})
	})
	r.GET("/ark-portraits/sessions/:id", arkPortGuard(ports.Sessions), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		session, err := ports.Sessions.ArkPortraitSessionStatus(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"session": session})
	})
	r.POST("/ark-portraits/sessions/:id/check", arkPortGuard(ports.Sessions), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-check:"+user.ID) {
			return
		}
		session, err := ports.Sessions.CheckArkPortraitSession(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"session": session})
	})
	r.POST("/ark-portraits/sessions/:id/cancel", arkPortGuard(ports.Sessions), func(c *gin.Context) {
		user, err := arkCurrentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		session, err := ports.Sessions.CancelArkPortraitSession(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"session": session})
	})
	// 认证页完成后由终端用户浏览器打开（多为未登录的手机），只凭一次性 state 识别会话。
	r.GET("/ark-portraits/callback/:state", arkPortGuard(ports.Sessions), func(c *gin.Context) {
		if !enforceArkPortraitRate(c, runtime, "ark-portrait-callback:"+c.ClientIP()) {
			return
		}
		target := ports.Sessions.HandleArkPortraitCallback(c.Request.Context(), c.Param("state"), c.Request.URL.Query())
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		c.Redirect(http.StatusFound, target)
	})
}
