package taskstore

import (
	"errors"
	"fmt"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

// MapCreateError projects task-admission persistence sentinels onto the user
// facing creation errors. Unknown errors stay unchanged so callers keep their
// original classification and never get a synthetic success.
func MapCreateError(err error, limit int) (error, bool) {
	message := ""
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		message = fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", limit)
	case errors.Is(err, repository.ErrInsufficientCredits):
		message = "积分不足，请先使用兑换码充值"
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		message = "所选模型已停用、归档或配置已更新，请重新选择"
	}
	if message == "" {
		return err, false
	}
	return kernel.WrapAppError(400, message, err), true
}
