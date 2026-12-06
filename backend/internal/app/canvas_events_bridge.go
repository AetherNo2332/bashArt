package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
)

// CanvasEventPage 服务画布命令事件的公共读面（PR189 D1）：owner 通道专用
// （裁决 D1-9：share/协作面不开放）。查询参数保持 HTTP 原子形态；合同规则
// （默认页大小、epoch 强制性、追赶分类）都在 commands 域内实现。
// 转发模式与 canvas_bridge.go 的 sync-status 先例一致。
func (s *Service) CanvasEventPage(ctx context.Context, userID, canvasID string, after int64, epoch string, limit int) (commands.CanvasEventPage, error) {
	cmds, _ := s.CanvasCommandServices()
	// 公共读面只需要 canvas.read；Principal 必须由 authz 铸造，绝不来自请求体。
	// ID-08 旧路径迁移债务：当前直接构造是消费端本地拼身份；R4/R5 必须改为消费
	// authz 铸造的 Principal/Grant 或 task ExecutionLease。禁止复制到新调用点，
	// 当前不能据此宣称授权边界已修复。
	principal := identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read"}}
	page, err := cmds.ReadCanvasEventPage(ctx, principal, canvasID, commands.CanvasEventQuery{After: after, Epoch: strings.TrimSpace(epoch), Limit: limit})
	if err != nil {
		return commands.CanvasEventPage{}, canvasEventPageError(err)
	}
	return page, nil
}

// canvasEventPageError 把 commands 域错误投影到统一 HTTP 信封：参数问题 400、
// 权限问题 403、画布不存在/已删除 404（沿用既有业务错误语义）；reason 原样
// 透传（invalid_argument / canvas_events_epoch_required / permission_denied /
// entity_deleted），前端按 reason 判断而不解析 msg。
func canvasEventPageError(err error) error {
	var commandErr *commands.Error
	if !errors.As(err, &commandErr) {
		return err
	}
	status := http.StatusBadRequest
	switch commandErr.Reason {
	case "permission_denied":
		status = http.StatusForbidden
	case "entity_deleted":
		status = http.StatusNotFound
	}
	return &AppError{Status: status, Code: status, Reason: kernel.ErrorReason(commandErr.Reason), Message: commandErr.Message}
}
