package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/channeladmin"
)

func RegisterFinanceRoutes(r *gin.RouterGroup, ports FinancePorts) {
	registerWalletRoutes(r, ports)
	registerFinanceIdentitySettingRoutes(r, ports)
	registerFinanceBillingSettingRoutes(r, ports)
	registerFinanceEmailSettingRoutes(r, ports)
	registerFinanceModelReadRoutes(r, ports)
	registerFinanceModelImportRoutes(r, ports)
	registerFinanceModelBatchRoutes(r, ports)
	registerFinanceModelMutationRoutes(r, ports)
	registerFinanceRedemptionRoutes(r, ports)
	registerFinanceBillingOrderRoutes(r, ports)
}

func saveChannelModel(c *gin.Context, ports FinancePorts, id string) {
	user, err := currentUser(c, ports.Identity)
	if err != nil {
		failService(c, err)
		return
	}
	var req channeladmin.ChannelModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	item, err := ports.ModelMutation.SaveAdminChannelModel(user, c.Param("id"), id, req)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"model": adminChannelModel(*item)})
}
