// Package taskcenter 是任务中心的领域服务：它把 authz 铸出的 principal、
// 任务控制面的 owner scope 和任务读模型串成一条只读链路，供 HTTP handler
// 通过窄端口调用。它不 import app、handler 或 service，也不持有进程级缓存。
package taskcenter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
)

var (
	// ErrUnavailable 表示任务中心依赖未装配完整；调用方必须失败关闭，
	// 不能回退到旧的任务读取接口。
	ErrUnavailable = errors.New("taskcenter: service is not configured")

	// ErrTaskNotFound 是任务中心对外的唯一“不可见”哨兵：跨 owner 的 ID、
	// 不存在的 ID 和已删除的任务都映射到它。它对应 task.ErrTaskNotFound，
	// handler 负责把它投影成 404，域包不依赖 HTTP。
	ErrTaskNotFound = errors.New("taskcenter: task not found")

	// ErrSummaryMissing 表示控制面已授权该任务可见，但按 owner 重新取行时
	// 找不到。这是数据不一致，不是扩大查询范围的理由。
	ErrSummaryMissing = errors.New("taskcenter: owner-fenced task row is missing")
)

// Options 装配任务中心。所有依赖都是必填：nil 依赖会让 New 返回错误，
// 而不是得到一个半接线的服务。
type Options struct {
	Repository *repository.Repository
	Control    task.ControlPlane
	Query      *taskcenterquery.QueryAdapter
	Factory    *authz.Factory
	Now        func() time.Time
}

// Service 是任务中心的只读领域服务。
type Service struct {
	repo    *repository.Repository
	control task.ControlPlane
	query   *taskcenterquery.QueryAdapter
	factory *authz.Factory
	now     func() time.Time
}

// New 校验全部依赖并返回失败关闭的服务。
func New(options Options) (*Service, error) {
	if options.Repository == nil || options.Control == nil || options.Query == nil || options.Factory == nil || options.Now == nil {
		return nil, ErrUnavailable
	}
	return &Service{
		repo:    options.Repository,
		control: options.Control,
		query:   options.Query,
		factory: options.Factory,
		now:     options.Now,
	}, nil
}

// PrincipalForUser 把已认证账号铸成唯一可用于查询的 principal。
// 角色只接受 user/admin，其余失败关闭；账号状态原样交给 authz 判断，
// 因此禁用账号会得到 authz.ErrAccountNotActive。
func (s *Service) PrincipalForUser(user *model.User) (identity.Principal, error) {
	if s == nil || s.factory == nil {
		return identity.Principal{}, ErrUnavailable
	}
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return identity.Principal{}, authz.ErrInvalidUserFacts
	}
	var role authz.AccountRole
	switch user.Role {
	case model.UserRoleUser:
		role = authz.AccountRoleUser
	case model.UserRoleAdmin:
		role = authz.AccountRoleAdmin
	default:
		return identity.Principal{}, authz.ErrInvalidUserFacts
	}
	return s.factory.User(authz.UserFacts{
		ID:           user.ID,
		Role:         role,
		Status:       authz.AccountStatus(user.Status),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	})
}

// ListSummaries 返回 principal 有权查看的任务摘要。
//
// 顺序以控制面返回的可见集合为准：先按控制面顺序收集 ID，再用 owner fence
// 重新加载行并补账务与上游请求 ID，绝不采用数据库返回顺序。projectID 只是
// 展示过滤，不参与授权。
func (s *Service) ListSummaries(ctx context.Context, principal identity.Principal, limit int, projectID string, activeOnly bool) ([]task.Summary, error) {
	if s == nil || s.repo == nil || s.query == nil {
		return nil, ErrUnavailable
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	filter := task.Filter{Limit: limit}
	if activeOnly {
		filter.Statuses = []task.Status{
			task.StatusQueued,
			task.StatusRunning,
			task.StatusSubmissionUncertain,
		}
	}
	page, err := s.query.List(ctx, principal, nil, filter)
	if err != nil {
		return nil, wrapQueryError(err)
	}
	ids := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		ids = append(ids, string(item.View.ID))
	}
	rows, err := s.repo.TasksForControlOwnerIDs(string(principal.Owner.Kind), principal.Owner.ID, ids)
	if err != nil {
		return nil, kernel.WrapAppError(500, "任务查询失败，请稍后重试", err)
	}
	byID := make(map[string]model.Task, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	orders, err := s.repo.BillingOrdersByTaskIDs(principal.Owner.ID, ids)
	if err != nil {
		return nil, kernel.WrapAppError(500, "任务查询失败，请稍后重试", err)
	}
	providerRequestIDs, err := s.repo.LatestProviderRequestIDsForTasks(ids)
	if err != nil {
		return nil, kernel.WrapAppError(500, "任务查询失败，请稍后重试", err)
	}
	projectFilter := strings.TrimSpace(projectID)
	summaries := make([]task.Summary, 0, len(page.Items))
	for _, item := range page.Items {
		row, ok := byID[string(item.View.ID)]
		if !ok {
			return nil, kernel.WrapAppError(500, "任务数据不一致，请稍后重试", ErrSummaryMissing)
		}
		if projectFilter != "" && row.ProjectID != projectFilter && row.CanvasID != projectFilter {
			continue
		}
		hydrateProviderRequestID(&row, orders, providerRequestIDs)
		summary := task.SummaryOf(row)
		if order, exists := orders[row.ID]; exists {
			summary.Billing = task.BillingSummaryOf(order)
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// Detail 返回一条 principal 有权查看的任务详情。控制面确认可见后仍按 owner
// 重新取行；取不到唯一一行就失败关闭，不回退到旧读取路径。
func (s *Service) Detail(ctx context.Context, principal identity.Principal, id string) (*model.Task, error) {
	if s == nil || s.repo == nil || s.query == nil {
		return nil, ErrUnavailable
	}
	view, err := s.query.Get(ctx, principal, task.TaskID(strings.TrimSpace(id)))
	if err != nil {
		return nil, wrapQueryError(err)
	}
	rows, err := s.repo.TasksForControlOwnerIDs(string(principal.Owner.Kind), principal.Owner.ID, []string{string(view.ID)})
	if err != nil {
		return nil, kernel.WrapAppError(500, "任务查询失败，请稍后重试", err)
	}
	if len(rows) != 1 {
		return nil, kernel.WrapAppError(500, "任务数据不一致，请稍后重试", ErrSummaryMissing)
	}
	task.HydrateProviderRequestID(s.repo, &rows[0])
	output := task.PublicTask(rows[0])
	return &output, nil
}

// hydrateProviderRequestID 只填补任务行上缺失的上游请求 ID，优先账务订单，
// 其次请求日志；已有值不覆盖。
func hydrateProviderRequestID(row *model.Task, orders map[string]model.BillingOrder, providerRequestIDs map[string]string) {
	if row.ProviderRequestID != "" {
		return
	}
	if order, exists := orders[row.ID]; exists && strings.TrimSpace(order.ProviderRequestID) != "" {
		row.ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
		return
	}
	if providerRequestID := providerRequestIDs[row.ID]; strings.TrimSpace(providerRequestID) != "" {
		row.ProviderRequestID = strings.TrimSpace(providerRequestID)
	}
}

// wrapQueryError 把控制面的 not-found 收成域包哨兵，并包成 404 的
// kernel.AppError：handler 用 failService 统一投影，域包不依赖 HTTP。
// errors.Is(err, ErrTaskNotFound) 仍可透过 AppError.Unwrap 判定。
func wrapQueryError(err error) error {
	if errors.Is(err, task.ErrTaskNotFound) {
		return kernel.WrapAppError(404, "任务不存在", fmt.Errorf("%w: %v", ErrTaskNotFound, err))
	}
	return kernel.WrapAppError(500, "任务查询失败，请稍后重试", err)
}
