package handler

import (
	"net/http"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/referral"

	"github.com/gin-gonic/gin"
)

// RegisterReferralRoutes 注册推广中心接口；开放资格和管理员权限都在 service 校验。
type ReferralPort interface {
	AdminReferralSetting(actor *model.User) (referral.ReferralSetting, error)
	UpdateReferralSetting(actor *model.User, setting referral.ReferralSetting) (referral.ReferralSetting, error)
	ReferralOverview(user *model.User) (*referral.ReferralOverview, error)
	ReferralInvitees(user *model.User, page, limit int) (*referral.ReferralInviteePage, error)
	ReferralCommissions(user *model.User, page, limit int) (*referral.ReferralCommissionPage, error)
	AdminReferralCommissions(actor *model.User, page, limit int) (*referral.ReferralCommissionPage, error)
}
type ReferralPorts struct {
	Identity CurrentUserReader
	Referral ReferralPort
}

func RegisterReferralRoutes(r *gin.RouterGroup, ports ReferralPorts) {
	registerUserReferralRoutes(r, ports)
	registerAdminReferralRoutes(r, ports)
}

func registerUserReferralRoutes(r *gin.RouterGroup, ports ReferralPorts) {
	r.GET("/referral", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		overview, err := ports.Referral.ReferralOverview(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, overview)
	})
	r.GET("/referral/invitees", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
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
		result, err := ports.Referral.ReferralInvitees(user, page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/referral/commissions", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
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
		result, err := ports.Referral.ReferralCommissions(user, page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}

func registerAdminReferralRoutes(r *gin.RouterGroup, ports ReferralPorts) {
	r.GET("/admin/settings/referral", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := ports.Referral.AdminReferralSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.PATCH("/admin/settings/referral", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
			return
		}
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req referral.ReferralSetting
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := ports.Referral.UpdateReferralSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	})
	r.GET("/admin/referral/commissions", func(c *gin.Context) {
		if productSupportPortMissing(ports.Identity) || productSupportPortMissing(ports.Referral) {
			failService(c, kernel.NewAppError(503, "referral routes are not configured"))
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
		result, err := ports.Referral.AdminReferralCommissions(user, page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
