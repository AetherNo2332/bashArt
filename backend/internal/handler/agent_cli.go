package handler

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const agentCLICommandMaxRunes = 16000

// RegisterAgentCLIRoutes 注册 canvas 调试 CLI 的直执行端点。
//
// 认证只有「登录 + app 层 CanvasProjectForUser 归属判据」；会话身份、审批、
// 幂等与审计全部由 app 层复用 4AI 现有 run / canvascommand 门面能力，
// handler 不引入也不转发第二套机制。
func RegisterAgentCLIRoutes(r *gin.RouterGroup, identity CurrentUserReader, commands CanvasCLIPort) {
	r.POST("/agent/canvas-cli/execute", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		var req struct {
			CanvasID  string `json:"canvasId" binding:"required"`
			Command   string `json:"command" binding:"required"`
			SessionID string `json:"sessionId,omitempty"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if utf8.RuneCountInString(req.Command) > agentCLICommandMaxRunes {
			fail(c, http.StatusBadRequest, errors.New("命令过长，最多 16000 个字符"))
			return
		}
		result, err := commands.ExecuteCanvasCommand(user.ID, req.CanvasID, req.SessionID, req.Command)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
