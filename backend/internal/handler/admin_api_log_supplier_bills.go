// 管理端供应商对账：在单次上游调用下登记与读取账单记录，历史不可覆盖。

package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerAdminAPILogSupplierBillRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/api-logs/:id/supplier-bills", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		rows, err := svc.AdminSupplierBills(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, rows)
	})
	r.POST("/admin/api-logs/:id/supplier-bills", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var req service.SupplierBillInput
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		row, err := svc.CreateSupplierBill(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, row)
	})
}
