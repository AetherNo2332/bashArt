package handler

import (
	"net/http"

	"mime/multipart"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"github.com/gin-gonic/gin"
)

type FeedbackPort interface {
	SubmitFeedback(actor *model.User, req feedback.SubmitFeedbackRequest) (*model.UserFeedback, error)
	MyFeedbacks(actor *model.User) ([]model.UserFeedback, error)
	UploadFeedbackAttachment(actor *model.User, header *multipart.FileHeader) (*model.FeedbackAttachment, error)
	AdminListFeedbacks(actor *model.User, filter feedback.FeedbackFilter) (*feedback.FeedbackListResult, error)
	AdminUpdateFeedback(actor *model.User, id string, req feedback.AdminUpdateFeedbackRequest) (*model.UserFeedback, error)
	AdminArchiveFeedback(actor *model.User, id string, archive bool) (*model.UserFeedback, error)
	AdminDeleteFeedback(actor *model.User, id string) error
}
type FeedbackPorts struct {
	Identity CurrentUserReader
	Feedback FeedbackPort
}

func RegisterFeedbackRoutes(r *gin.RouterGroup, ports FeedbackPorts) {
	registerUserFeedbackRoutes(r, ports)
	registerAdminFeedbackReviewRoutes(r, ports)
	registerAdminFeedbackLifecycleRoutes(r, ports)
}

func registerUserFeedbackRoutes(r *gin.RouterGroup, ports FeedbackPorts) {
	// 用户提交反馈
	r.POST("/feedbacks", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		var req feedback.SubmitFeedbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		fb, err := ports.Feedback.SubmitFeedback(user, req)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	})

	// 用户查看自己的反馈列表（我的收件箱）
	r.GET("/feedbacks/my", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		list, err := ports.Feedback.MyFeedbacks(user)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, list)
	})

	// 上传反馈附件（支持图片与视频）
	r.POST("/feedbacks/attachments", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		// 限制请求体上限 55MB（50MB 附件 + 表单头）
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 55*1024*1024)
		file, err := c.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		attachment, err := ports.Feedback.UploadFeedbackAttachment(user, file)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, attachment)
	})

}

func registerAdminFeedbackReviewRoutes(r *gin.RouterGroup, ports FeedbackPorts) {
	// 管理员获取全量反馈列表
	r.GET("/admin/feedbacks", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		filter := feedback.FeedbackFilter{
			Type:    c.Query("type"),
			Status:  c.Query("status"),
			Keyword: c.Query("keyword"),
			Page:    page,
			Limit:   limit,
		}

		if arch := c.Query("archived"); arch == "true" || arch == "1" {
			v := true
			filter.Archived = &v
		} else if arch == "false" || arch == "0" {
			v := false
			filter.Archived = &v
		}

		result, err := ports.Feedback.AdminListFeedbacks(user, filter)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, result)
	})

	// 管理员更新处理状态及回复
	r.PATCH("/admin/feedbacks/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		var req feedback.AdminUpdateFeedbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		fb, err := ports.Feedback.AdminUpdateFeedback(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	})

}

func registerAdminFeedbackLifecycleRoutes(r *gin.RouterGroup, ports FeedbackPorts) {
	// 管理员归档反馈
	r.POST("/admin/feedbacks/:id/archive", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		fb, err := ports.Feedback.AdminArchiveFeedback(user, c.Param("id"), true)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	})

	// 管理员取消归档
	r.POST("/admin/feedbacks/:id/unarchive", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		fb, err := ports.Feedback.AdminArchiveFeedback(user, c.Param("id"), false)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	})

	// 管理员删除反馈
	r.DELETE("/admin/feedbacks/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Feedback) {
			failService(c, kernel.NewAppError(503, "feedback routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}

		if err := ports.Feedback.AdminDeleteFeedback(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}

		ok(c, gin.H{"ok": true})
	})
}
