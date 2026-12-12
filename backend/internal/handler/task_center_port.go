package handler

import (
	"context"
	"errors"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// errTaskCenterUnavailable 是任务中心端口未装配时的公开失败原因。
var errTaskCenterUnavailable = errors.New("任务中心暂不可用，请稍后重试")

// TaskCenterQuery 是任务中心路由依赖的窄端口。它只描述列表与详情两个读操作，
// 由 internal/taskcenter.Service 实现，具体装配在 cmd/server。handler 不认识
// 控制面、repository 或 owner scope。
type TaskCenterQuery interface {
	PrincipalForUser(*model.User) (identity.Principal, error)
	ListSummaries(context.Context, identity.Principal, int, string, bool) ([]task.Summary, error)
	Detail(context.Context, identity.Principal, string) (*model.Task, error)
}

var taskCenterQuery TaskCenterQuery

// ConfigureTaskCenter 安装任务中心端口。未装配时任务中心路由返回 503，
// 绝不回退到旧的任务读取接口。
func ConfigureTaskCenter(tc TaskCenterQuery) {
	taskCenterQuery = tc
}
