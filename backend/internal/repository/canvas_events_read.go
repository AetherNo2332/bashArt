package repository

import (
	"yingce/backend/internal/model"
)

// 公共命令事件读面（PR189 D1）的仓储查询。事件分页复用既有
// CommandEvents（owner_id+canvas_id+sequence>after 升序取页，见
// canvas_commands.go），本文件只补权威水位读取；不修改既有函数。
// 缺失/超窗判定不需要单独的“最小可追溯序列”查询：事件行按 sequence 升序
// 返回后，首页行的 sequence 即当前可追溯下界（零清理现状下判定路径不可达，
// 设计文档 D1-4），由 commands 域在单事务内比较。

// CanvasEventsWatermark 是一个画布的权威追赶水位：canvas_projects 权威行、
// 当前文档世代、事件序号水位与墓碑标记。调用方必须已持有画布锁
// （LockCanvasWrite / CommandTransaction），保证水位与后续事件页同一视图。
type CanvasEventsWatermark struct {
	// Canvas 是 canvas_projects 权威行；revision 与文档 JSON 的公共参照。
	Canvas *model.CanvasProject
	// Epoch 是当前文档世代 ID；世代行从未建立时为空串。
	Epoch string
	// EventSeq 是权威事件序号水位（CanvasDocumentEpoch.EventSeq）。
	EventSeq int64
	// Deleted 标记世代行处于墓碑状态（画布已删除、尚未清理的过渡态）。
	Deleted bool
	// Seeded 表示 CanvasDocumentEpoch 行存在。
	Seeded bool
}

// CanvasEventsWatermark 读取画布权威行与世代行，组装公共读面水位。
// 画布行缺失按 GORM ErrRecordNotFound 返回，由调用方映射 404 语义；
// 世代行缺失是允许的防御态（尚未发生任何命令写入），水位按零处理。
func (r *Repository) CanvasEventsWatermark(ownerID, canvasID string) (CanvasEventsWatermark, error) {
	canvas, err := r.CanvasProjectForUser(ownerID, canvasID)
	if err != nil {
		return CanvasEventsWatermark{}, err
	}
	out := CanvasEventsWatermark{Canvas: canvas}
	epoch, err := r.CommandEpoch(ownerID, canvasID)
	if err != nil {
		if r.IsMissing(err) {
			return out, nil
		}
		return out, err
	}
	out.Epoch = epoch.Epoch
	out.EventSeq = epoch.EventSeq
	out.Deleted = epoch.Deleted
	out.Seeded = true
	return out, nil
}
