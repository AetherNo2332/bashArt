package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// moderationActor 统一处理审核接口的身份：admin 为真时要求管理员。
// 所有审核响应都带 private, no-store——举报与处置记录不应进任何共享缓存。
func moderationActor(c *gin.Context, svc *service.Service, admin bool) *model.User {
	c.Header("Cache-Control", "private, no-store")
	user, err := currentUser(c, svc)
	if err == nil && admin {
		err = svc.RequireAdmin(user)
	}
	if err != nil {
		failService(c, err)
		return nil
	}
	return user
}

func moderationBody(c *gin.Context, value any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
	if err := c.ShouldBindJSON(value); err != nil {
		fail(c, http.StatusBadRequest, err)
		return false
	}
	return true
}

// RegisterModerationRoutes 注册用户侧举报接口。后台接口见 registerAdminModerationRoutes。
func RegisterModerationRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/abuse/contact", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		result, err := svc.PublicModerationContact()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/abuse/reports", func(c *gin.Context) {
		user := moderationActor(c, svc, false)
		if user == nil {
			return
		}
		var req service.ModerationReportRequest
		if !moderationBody(c, &req) {
			return
		}
		result, err := svc.SubmitModerationReport(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/abuse/my", func(c *gin.Context) {
		user := moderationActor(c, svc, false)
		if user == nil {
			return
		}
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.ListModerationCases(user, false, "", page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/abuse/evidence", func(c *gin.Context) {
		user := moderationActor(c, svc, false)
		if user == nil {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 21*1024*1024)
		file, err := c.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}
		if file.Size > 20*1024*1024 {
			fail(c, http.StatusBadRequest, service.BadAuthRequest("证据文件不能超过 20MB"))
			return
		}
		result, err := svc.UploadFeedbackAttachment(user, file)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}

func registerAdminModerationRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/moderation/settings", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		result, err := svc.ModerationSettings(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.PUT("/admin/moderation/settings", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		var req service.ModerationSettings
		if !moderationBody(c, &req) {
			return
		}
		result, err := svc.SaveModerationSettings(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/admin/moderation/patrols", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		result, err := svc.AdminModerationPatrols(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/moderation/patrols", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		var req struct {
			Note string `json:"note"`
		}
		if !moderationBody(c, &req) {
			return
		}
		if err := svc.RecordModerationPatrol(user, req.Note); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
	r.GET("/admin/moderation/cases", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.ListModerationCases(user, true, c.Query("status"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/admin/moderation/cases/:id", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		result, err := svc.AdminModerationDetail(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/moderation/cases/:id/actions", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		var req service.ModerationActionRequest
		if !moderationBody(c, &req) {
			return
		}
		result, err := svc.ActOnModeration(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/moderation/cases/:id/export", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		result, err := svc.ExportModerationCase(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	registerModerationEvidenceRoute(r, svc)
}

// 证据读取单独注册：它是唯一对隔离的**有意旁路**，与普通后台接口分开更好审。
func registerModerationEvidenceRoute(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/moderation/cases/:id/resources/:resourceId", func(c *gin.Context) {
		user := moderationActor(c, svc, true)
		if user == nil {
			return
		}
		result, err := svc.PrepareModerationEvidence(user, c.Param("id"), c.Param("resourceId"), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		serveResourceDelivery(c, result, "private, no-store", "attachment")
	})
}
