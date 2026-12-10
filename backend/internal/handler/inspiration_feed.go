package handler

import (
	"net/http"
	"time"

	"yingce/backend/internal/inspirations"

	"github.com/gin-gonic/gin"
)

// RegisterInspirationFeedRoutes 注册灵感上新：公开读取上新条目（匿名访客也能看到灵感大厅），管理员查看状态、开关与立即同步。
func RegisterInspirationFeedRoutes(r *gin.RouterGroup, users CurrentUserReader, feed InspirationFeedPort) {
	r.GET("/public/inspirations/feed", func(c *gin.Context) {
		if !enforceRateLimit(c, "public-inspirations:"+c.ClientIP(), 120, time.Minute) {
			return
		}
		feed, err := feed.Feed()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, feed)
	})
	r.GET("/admin/settings/inspiration-feed", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := feed.AdminStatus(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"status": status})
	})
	r.PATCH("/admin/settings/inspiration-feed", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
		var input inspirations.SettingsUpdate
		if err := c.ShouldBindJSON(&input); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		status, err := feed.UpdateSettings(user, input)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"status": status})
	})
	r.POST("/admin/settings/inspiration-feed/sync", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := feed.SyncNow(c.Request.Context(), user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"status": status})
	})
}
