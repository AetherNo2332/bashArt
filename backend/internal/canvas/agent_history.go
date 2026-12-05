package canvas

import (
	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CaptureDocumentHistory 供 Agent 画布命令使用：画布行已由命令层以 revision CAS 写入，
// 这里只在同一事务里按与浏览器保存相同的间隔和条数上限记录历史快照。
func CaptureDocumentHistory(repo *repository.Repository, before *model.CanvasProject, after model.CanvasProject, reason string) error {
	var beforeDoc map[string]any
	if before != nil {
		var err error
		beforeDoc, _, err = repo.CanvasDocumentForProject(before)
		if err != nil {
			return err
		}
	}
	afterDoc, _, err := repo.CanvasDocumentForProject(&after)
	if err != nil {
		return err
	}
	return snapshots.CaptureDocumentHistory(repo, before, beforeDoc, after, afterDoc, reason)
}
