package task

import (
	"context"
	"errors"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Service 是 task 模块对 app 暴露的最小查询门面。当前只收单任务读取；
// 列表与 Agent 事实投影在后续 Step 1 子步迁入，避免一次搬运过多 app 依赖。
type Service struct {
	repo *repository.Repository
}

// New 构造查询门面；repo 为空时所有查询显式失败，不做默认放行。
func New(repo *repository.Repository) *Service {
	return &Service{repo: repo}
}

// Query 按归属读取一条任务，并补齐只在服务端可见的上游请求 ID。
func (s *Service) Query(ctx context.Context, userID, taskID string) (*model.Task, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("task service unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return nil, err
	}
	HydrateProviderRequestID(s.repo, value)
	return value, nil
}

// HydrateProviderRequestID 在任务行尚未写回上游请求 ID 时，从账务订单与
// 请求日志补齐；它只填补空值，不覆盖任务行已有的事实。
func HydrateProviderRequestID(repo *repository.Repository, value *model.Task) {
	if value == nil || value.ProviderRequestID != "" || repo == nil {
		return
	}
	if value.BillingOrderID != "" {
		if order, err := repo.BillingOrder(value.BillingOrderID); err == nil {
			value.ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
		}
	}
	if value.ProviderRequestID == "" {
		if providerRequestID, err := repo.LatestProviderRequestIDForTask(value.ID); err == nil {
			value.ProviderRequestID = providerRequestID
		}
	}
}
