package handler

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/eventbus/frame"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// dramaAuth is the only request-identity surface the drama routes consume.
// The concrete service satisfies it; each route group embeds it so a group can
// reach neither the rest of Service nor persistence.
type dramaAuth interface {
	CurrentUser(cookieValue string) (*model.User, error)
}

// dramaArchiveWriter streams a prepared archive. It is separate from the
// preparing methods because the response has already started when it runs.
type dramaArchiveWriter interface {
	WriteDramaArchive(ctx context.Context, userID string, archive *service.DramaArchive, out io.Writer) error
}

// dramaRoute 统一短剧接口的鉴权、请求体上限和响应封装；业务校验与归属检查全部在 service 内完成。
func dramaRoute(auth dramaAuth, bodyLimit int64, fn func(c *gin.Context, userID string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := auth.CurrentUser(sessionCookie(c))
		if err != nil {
			failService(c, err)
			return
		}
		if bodyLimit > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
		}
		data, err := fn(c, user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	}
}

// streamDramaArchive 在校验通过后才写响应头；写出中断（用户取消、存储读取失败）只记录日志，响应已开始无法再改状态码。
func streamDramaArchive(c *gin.Context, writer dramaArchiveWriter, userID string, archive *service.DramaArchive) {
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archive.FileName}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	if err := frame.NewSSEWriter(c.Writer).Flush(); err != nil {
		slog.Warn("drama archive response interrupted", "error", err)
		return
	}
	if err := writer.WriteDramaArchive(c.Request.Context(), userID, archive, c.Writer); err != nil {
		slog.Warn("drama archive download interrupted", "error", err)
	}
}

func bindDramaJSON(c *gin.Context, target any) error {
	if err := c.ShouldBindJSON(target); err != nil {
		return service.BadAuthRequest("请求格式错误")
	}
	return nil
}

func registerDramaRoutes(r *gin.RouterGroup, ports DramaHTTPPorts) {
	registerDramaProjectRoutes(r, ports.Project)
	registerDramaLifecycleRoutes(r, ports.Lifecycle)
	registerDramaChapterRoutes(r, ports.Chapter)
	registerDramaEpisodeRoutes(r, ports.Episode)
	registerDramaSegmentRoutes(r, ports.Segment)
	registerDramaCanvasRoutes(r, ports.Canvas)
	registerDramaExportRoutes(r, ports.Export)
	registerDramaCastRoutes(r, ports.Cast)
	registerDramaVoiceRoutes(r, ports.Voice)
}
