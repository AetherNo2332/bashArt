package handler

import (
	"net/http"
	"time"

	"yingce/backend/internal/poselibrary"

	"github.com/gin-gonic/gin"
)

func registerUserPoseLibraryRoutes(r *gin.RouterGroup, users PoseLibraryUserPort, library PoseLibraryPort, runtime RuntimePolicyReader) {
	r.GET("/pose-library/poses", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		page, pageSize, err := parsePaginationQuery(c, 24)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		catalog, err := library.Catalog(user, poselibrary.CatalogQuery{
			Keyword: c.Query("keyword"), System: c.Query("system"), Category: c.Query("category"), Angle: c.Query("angle"), Page: page, PageSize: pageSize,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, catalog)
	})
	r.GET("/pose-library/items/:id/thumb", func(c *gin.Context) { servePoseLibraryFile(c, users, library, poselibrary.FileThumb) })
	r.GET("/pose-library/items/:id/image", func(c *gin.Context) { servePoseLibraryFile(c, users, library, poselibrary.FileImage) })
	r.POST("/pose-library/use", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "pose-library-use:"+user.ID, policy.Request.ResourceImportPerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req struct {
			IDs []string `json:"ids"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		items, err := library.UseItems(user, req.IDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})
}
