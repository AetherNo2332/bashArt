package handler

import (
	"net/http"
	"reflect"
	"time"

	"mime/multipart"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"github.com/gin-gonic/gin"
)

type AnnouncementPort interface {
	AdminAnnouncementPage(actor *model.User, query announcement.ListQuery) (*announcement.AnnouncementPage, error)
	CreateAnnouncement(actor *model.User, req announcement.CreateAnnouncementRequest) (*model.Announcement, error)
	UpdateAnnouncement(actor *model.User, id string, req announcement.UpdateAnnouncementRequest) (*model.Announcement, error)
	CloseAnnouncement(actor *model.User, id string) (*model.Announcement, error)
	UserAnnouncements(user *model.User) (*announcement.UserAnnouncementFeed, error)
	MarkAnnouncementsRead(user *model.User, announcementIDs []string) (int64, error)
	ActiveBannerAnnouncements() ([]model.BannerAnnouncement, error)
	AdminBannerAnnouncementPage(actor *model.User, query announcement.ListQuery) (*announcement.BannerAnnouncementPage, error)
	CreateBannerAnnouncement(actor *model.User, req announcement.CreateBannerAnnouncementRequest) (*model.BannerAnnouncement, error)
	UpdateBannerAnnouncement(actor *model.User, id string, req announcement.UpdateBannerAnnouncementRequest) (*model.BannerAnnouncement, error)
	DeleteBannerAnnouncement(actor *model.User, id string) error
	UploadAnnouncementImage(actor *model.User, header *multipart.FileHeader) (*model.Resource, error)
	DiscardAnnouncementImage(actor *model.User, resourceID string) error
	PrepareAnnouncementImageDelivery(actor *model.User, announcementID string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error)
}
type AnnouncementPorts struct {
	Identity      CurrentUserReader
	Announcements AnnouncementPort
}

func RegisterAnnouncementRoutes(r *gin.RouterGroup, ports AnnouncementPorts, runtime RuntimePolicyReader) {
	registerUserAnnouncementRoutes(r, ports)
	registerAdminAnnouncementCreationRoutes(r, ports)
	registerAdminAnnouncementImageRoutes(r, ports, runtime)
	registerAdminAnnouncementMutationRoutes(r, ports)
	registerAdminBannerAnnouncementCreationRoutes(r, ports)
	registerAdminBannerAnnouncementMutationRoutes(r, ports)
}

func registerUserAnnouncementRoutes(r *gin.RouterGroup, ports AnnouncementPorts) {
	r.GET("/banner-announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		banners, err := ports.Announcements.ActiveBannerAnnouncements()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"banners": banners})
	})
	r.GET("/announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		feed, err := ports.Announcements.UserAnnouncements(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, feed)
	})
	r.GET("/announcements/:id/image", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		delivery, err := ports.Announcements.PrepareAnnouncementImageDelivery(user, c.Param("id"), resourceAccessOptions(c), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		serveResourceDelivery(c, delivery, "private, no-cache", "")
	})

	r.POST("/announcements/read", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			AnnouncementIDs []string `json:"announcementIds"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		unreadCount, err := ports.Announcements.MarkAnnouncementsRead(user, req.AnnouncementIDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"unreadCount": unreadCount})
	})

}

func registerAdminAnnouncementCreationRoutes(r *gin.RouterGroup, ports AnnouncementPorts) {
	r.GET("/admin/announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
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
		announcements, err := ports.Announcements.AdminAnnouncementPage(user, announcement.ListQuery{Keyword: c.Query("keyword"), Status: c.Query("status"), Page: page, Limit: limit})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, announcements)
	})

	r.POST("/admin/announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req announcement.CreateAnnouncementRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		announcement, err := ports.Announcements.CreateAnnouncement(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"announcement": announcement})
	})

}

func registerAdminAnnouncementImageRoutes(r *gin.RouterGroup, ports AnnouncementPorts, runtime RuntimePolicyReader) {
	r.POST("/admin/announcement-images", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if productSupportPortMissing(runtime) {
			failService(c, kernel.NewAppError(503, "announcement runtime policy is not configured"))
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "admin-announcement-image-upload:"+user.ID, policy.Request.ResourceUploadPerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, announcement.AnnouncementImageMaxBytes+(1<<20))
		file, err := c.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		resource, err := ports.Announcements.UploadAnnouncementImage(user, file)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"resource": resource})
	})

	r.DELETE("/admin/announcement-images/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.Announcements.DiscardAnnouncementImage(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})

}

func registerAdminAnnouncementMutationRoutes(r *gin.RouterGroup, ports AnnouncementPorts) {
	r.PATCH("/admin/announcements/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req announcement.UpdateAnnouncementRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		announcement, err := ports.Announcements.UpdateAnnouncement(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"announcement": announcement})
	})

	r.POST("/admin/announcements/:id/close", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		announcement, err := ports.Announcements.CloseAnnouncement(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"announcement": announcement})
	})

}

func registerAdminBannerAnnouncementCreationRoutes(r *gin.RouterGroup, ports AnnouncementPorts) {
	r.GET("/admin/banner-announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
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
		banners, err := ports.Announcements.AdminBannerAnnouncementPage(user, announcement.ListQuery{
			Keyword: c.Query("keyword"),
			Status:  c.Query("status"),
			Page:    page,
			Limit:   limit,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, banners)
	})

	r.POST("/admin/banner-announcements", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req announcement.CreateBannerAnnouncementRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		banner, err := ports.Announcements.CreateBannerAnnouncement(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"banner": banner})
	})

}

func registerAdminBannerAnnouncementMutationRoutes(r *gin.RouterGroup, ports AnnouncementPorts) {
	r.PUT("/admin/banner-announcements/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req announcement.UpdateBannerAnnouncementRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		banner, err := ports.Announcements.UpdateBannerAnnouncement(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"banner": banner})
	})

	r.DELETE("/admin/banner-announcements/:id", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Announcements) {
			failService(c, kernel.NewAppError(503, "announcement routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := ports.Announcements.DeleteBannerAnnouncement(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})
}

// productSupportPortMissing detects a nil interface and a typed nil without calling it.
func productSupportPortMissing(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
