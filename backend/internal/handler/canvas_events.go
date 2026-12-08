package handler

import (
	"net/http"
	"strconv"
	"strings"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// registerCanvasEventsRoute 挂载画布命令事件公共读面（PR189 D1）。
// 由 RegisterCanvasAPI 在 canvas 路由分组（history/realtime 旁）调用一次；
// 不放进 RegisterUserDataRoutes：该文件与其中函数的行数已被架构守卫
// baseline 冻结，加行即违规。路由必须与 openapi.yaml 的
// /canvas-projects/{id}/events 保持一致（合同守卫）。
func registerCanvasEventsRoute(r *gin.RouterGroup, identity CurrentUserReader, events CanvasEventsPort) {
	r.GET("/canvas-projects/:id/events", canvasEventsHandler(identity, events))
}

func canvasEventsHandler(identity CurrentUserReader, events CanvasEventsPort) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		after, epoch, limit, parseErr := parseCanvasEventsQuery(c)
		if parseErr != nil {
			fail(c, http.StatusBadRequest, parseErr)
			return
		}
		page, err := events.CanvasEventPage(c.Request.Context(), user, c.Param("id"), after, epoch, limit)
		if err != nil {
			failService(c, err)
			return
		}
		// 权威水位+追赶分类是时点事实：投影页不得缓存。
		c.Header("Cache-Control", "no-store")
		ok(c, page)
	}
}

// parseCanvasEventsQuery 只做 HTTP 入参的字符串解析（缺省/非法数字→400）；
// 合同规则（limit 默认与上界、after≥0、after>0 必带 epoch）由 commands 域
// 统一裁决，机器可读 reason=invalid_argument / canvas_events_epoch_required。
func parseCanvasEventsQuery(c *gin.Context) (after int64, epoch string, limit int, err error) {
	if raw := strings.TrimSpace(c.Query("after")); raw != "" {
		parsed, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			return 0, "", 0, service.BadAuthRequest("事件游标无效")
		}
		after = parsed
	}
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			return 0, "", 0, service.BadAuthRequest("事件页大小无效")
		}
		limit = parsed
	}
	epoch = strings.TrimSpace(c.Query("epoch"))
	return after, epoch, limit, nil
}
