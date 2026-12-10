package handler

import (
	"errors"
	"io"
	"net/http"

	"yingce/backend/internal/poselibrary"

	"github.com/gin-gonic/gin"
)

func registerAdminPoseLibraryMutationRoutes(r *gin.RouterGroup, users CurrentUserReader, library PoseLibraryPort) {
	r.POST("/admin/pose-library/sync", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req poselibrary.SyncRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := library.SyncImages(c.Request.Context(), user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/pose-library/items", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, poselibrary.MaxImageBytes+(1<<20))
		defer cleanupMultipartForm(c)
		data, err := readMultipartFile(c, "file", poselibrary.MaxImageBytes)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := library.CreateCustomItem(user, poselibrary.CreateItemRequest{
			Name: c.PostForm("name"), System: c.PostForm("system"), Category: c.PostForm("category"), Angle: c.PostForm("angle"), Code: c.PostForm("code"), Data: data,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})
	r.PATCH("/admin/pose-library/items/:id", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req poselibrary.UpdateItemRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := library.UpdateItem(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})
	r.DELETE("/admin/pose-library/items/:id", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		if err := library.DeleteItem(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})
	r.POST("/admin/pose-library/bulk", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var req poselibrary.BulkRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := library.Bulk(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
