package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
)

func RegisterCreationRoutes(r *gin.RouterGroup, svc CreationHTTPPort) {
	r = r.Group("", step14PortGuard(svc))
	read := func(action string) gin.HandlerFunc {
		return func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var value json.RawMessage
			switch action {
			case "list":
				value, err = svc.ListCreationRunsRaw(user.ID)
			case "get":
				value, err = svc.GetCreationRunRaw(user.ID, c.Param("id"))
			case "snapshot":
				value, err = svc.CreationCanvasSnapshotRaw(user.ID, c.Param("id"))
			}
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, value)
		}
	}
	write := func(action string) gin.HandlerFunc {
		return func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
			var req json.RawMessage
			if err = c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			var value json.RawMessage
			id := c.Param("id")
			switch action {
			case "create":
				value, err = svc.CreateCreationRunRaw(user.ID, req)
			case "prepare":
				value, err = svc.PrepareCreationSubmissionRaw(user.ID, id, req)
			case "approve":
				value, err = svc.ApproveCreationSubmissionsRaw(user.ID, id, req)
			case "refresh-quote":
				value, err = svc.RefreshCreationSubmissionRaw(user.ID, id, req)
			case "execute":
				value, err = svc.ExecuteCreationSubmissionRaw(user.ID, id, req)
			case "canvas":
				value, err = svc.CreateRunCanvasRaw(user.ID, id, req)
			case "commit":
				value, err = svc.CommitCreationCanvasRaw(user.ID, id, req)
			default:
				value, err = svc.ChangeCreationRunRaw(user.ID, id, action, req)
			}
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, value)
		}
	}
	r.GET("/creation-runs", read("list"))
	r.POST("/creation-runs", write("create"))
	r.GET("/creation-runs/:id", read("get"))
	r.PATCH("/creation-runs/:id", write("save"))
	for _, action := range []string{"claim", "heartbeat", "release", "proposal-approve", "proposal-invalidate"} {
		r.POST("/creation-runs/:id/"+action, write(action))
	}
	r.POST("/creation-runs/:id/submissions/prepare", write("prepare"))
	r.POST("/creation-runs/:id/submissions/approve", write("approve"))
	r.POST("/creation-runs/:id/submissions/refresh", write("refresh-quote"))
	r.POST("/creation-runs/:id/execute", write("execute"))
	r.POST("/creation-runs/:id/canvas", write("canvas"))
	r.GET("/creation-runs/:id/canvas-snapshot", read("snapshot"))
	r.POST("/creation-runs/:id/canvas-commit", write("commit"))
}
