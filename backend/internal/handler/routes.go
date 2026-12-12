package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/eventbus/frame"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func handleCreateTaskRoute(ports TaskWritePorts, runtime RuntimePolicyReader) gin.HandlerFunc {
	svc := ports.Tasks
	return func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "tasks:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
		var req service.CreateTaskRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		req.TraceID = TraceID(c)
		req.RequestID = RequestID(c)
		if strings.TrimSpace(req.IdempotencyKey) == "" {
			req.IdempotencyKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		}
		raw, encoded := marshalHandlerRequest(c, req)
		if !encoded {
			return
		}
		task, err := svc.SubmitTaskRaw(user.ID, raw, req.TraceID, req.RequestID)
		if err != nil {
			var appErr *service.AppError
			var modelErr *service.ModelError
			if _, isPlatform := cp.AsError(err); isPlatform || errors.As(err, &appErr) || errors.As(err, &modelErr) {
				failService(c, err)
				return
			}
			fail(c, http.StatusBadRequest, err)
			return
		}
		ok(c, task)
	}
}

func RegisterTaskRoutes(r *gin.RouterGroup, ports TaskWritePorts, runtime RuntimePolicyReader, reads TaskReadPorts) {
	svc := ports.Tasks
	r.GET("/admin/text-replay-stats", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		stats, err := svc.AdminTextReplayStats(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, stats)
	})
	r.POST("/tasks", handleCreateTaskRoute(ports, runtime))
	registerTimelineTaskRoutes(r, ports, runtime)
	r.GET("/tasks", handleTaskListRoute(reads.Identity))
	registerTaskReadRoutes(r, reads, runtime)
	r.POST("/tasks/:id/text-deltas", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Content string `json:"content"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := svc.AppendTaskTextDelta(user.ID, c.Param("id"), req.Content)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})
	r.GET("/tasks/:id/text-deltas", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		after, err := taskTextEventCursor(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.TaskTextReplay(user.ID, c.Param("id"), after)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/tasks/:id/text-events", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		after, err := taskTextEventCursor(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		initial, err := svc.CachedTaskTextReplay(c.Request.Context(), user.ID, c.Param("id"), after)
		if err != nil {
			failService(c, err)
			return
		}
		streamTaskTextEvents(c, svc, user.ID, c.Param("id"), after, initial)
	})
	r.POST("/tasks/:id/retry", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		task, err := svc.RetryTask(user.ID, c.Param("id"))
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		ok(c, task)
	})
	r.POST("/tasks/:id/recover-media", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "task-media-recovery:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		task, err := svc.RecoverTaskMedia(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, task)
	})
	r.POST("/tasks/:id/query-provider", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := svc.QueryFailedVideoTask(c.Request.Context(), user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/tasks/:id/cancel", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		task, err := svc.CancelTask(c.Request.Context(), user.ID, c.Param("id"))
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		ok(c, task)
	})
	r.POST("/tasks/:id/text-replay-complete", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Text string `json:"text"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		task, err := svc.CompleteTextReplayTask(user.ID, c.Param("id"), req.Text)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		ok(c, task)
	})
	r.GET("/tasks/:id/logs", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		logs, err := svc.TaskLogs(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, logs)
	})
}

func taskTextEventCursor(c *gin.Context) (int64, error) {
	return frame.ReadMaxNumericCursor(c.Request)
}

func streamTaskTextEvents(c *gin.Context, svc TaskTextReplayPort, userID string, taskID string, after int64, replay *service.TextReplayResult) {
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	if _, err := fmt.Fprint(c.Writer, ": connected\n\n"); err != nil {
		return
	}
	c.Writer.Flush()
	writer := frame.NewSSEWriter(c.Writer)
	lastStatus := replay.Status
	lastStage := replay.Stage
	lastProgress := replay.Progress
	_ = writer.WriteJSONSequence(0, "progress", map[string]any{"status": replay.Status, "stage": replay.Stage, "progress": replay.Progress})

	pollTicker := time.NewTicker(750 * time.Millisecond)
	heartbeatTicker := time.NewTicker(15 * time.Second)
	defer pollTicker.Stop()
	defer heartbeatTicker.Stop()
	for {
		for _, delta := range replay.Deltas {
			_ = writer.WriteJSONSequence(delta.Sequence, "delta", map[string]any{"sequence": delta.Sequence, "content": delta.Content})
			after = delta.Sequence
		}
		if replay.Complete {
			_ = writer.WriteJSONSequence(0, "terminal", replay)
			return
		}
		select {
		case <-c.Request.Context().Done():
			return
		case <-heartbeatTicker.C:
			if err := writer.WriteHeartbeat(); err != nil {
				return
			}
		case <-pollTicker.C:
		}
		next, err := svc.CachedTaskTextReplay(c.Request.Context(), userID, taskID, after)
		if err != nil {
			_ = writer.WriteJSONSequence(0, "error", map[string]string{"message": "任务文本流不可用"})
			return
		}
		if next.Status != lastStatus || next.Stage != lastStage || next.Progress != lastProgress {
			_ = writer.WriteJSONSequence(0, "progress", map[string]any{"status": next.Status, "stage": next.Stage, "progress": next.Progress})
			lastStatus, lastStage, lastProgress = next.Status, next.Stage, next.Progress
		}
		replay = next
	}
}

func registerTimelineTaskRoutes(r *gin.RouterGroup, ports TaskWritePorts, runtime RuntimePolicyReader) {
	svc := ports.Tasks

	r.POST("/timeline/transcriptions", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "timeline-ts:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		var req service.TimelineTranscriptionCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		task, err := svc.CreateTimelineTranscriptionTask(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, task)
	})
	r.POST("/timeline/renders", func(c *gin.Context) {
		user, err := currentUser(c, ports.Identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "timeline-render:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<20)
		var req service.TimelineRenderCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		raw, encoded := marshalHandlerRequest(c, req)
		if !encoded {
			return
		}
		task, err := svc.CreateTimelineRenderTaskRaw(user.ID, raw)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, task)
	})
}
