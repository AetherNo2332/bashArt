package creationplatform

import (
	"context"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxEventPageLimit 是单页事件上限，也是未指定 limit 时的默认值。
	MaxEventPageLimit = 200
	// EventRetention 是事件保留期；更早的事件由后台清理，消费者需先读快照再续读。
	EventRetention = 7 * 24 * time.Hour
)

// Service 是平台的合同实现：提交、报价与目录的合同校验和幂等回放，任务快照、
// 事件游标、动作门禁与额度汇总都在这里。持久化、任务控制面与生成编排只经端口访问。
type Service struct {
	submissions SubmissionStore
	tasks       TaskStore
	events      EventStore
	control     TaskControl
	accounts    AccountStore
	generation  GenerationGateway
}

// NewService 装配平台服务；GenerationGateway 缺失时提交、报价与目录 fail closed。
func NewService(submissions SubmissionStore, tasks TaskStore, events EventStore, control TaskControl, accounts AccountStore, generation GenerationGateway) *Service {
	return &Service{submissions: submissions, tasks: tasks, events: events, control: control, accounts: accounts, generation: generation}
}

// ExistingSubmission 处理同一幂等作用域的已有记录：同内容返回原任务快照，异内容返回冲突。
// 没有记录时返回 nil，由调用方继续创建。
func (s *Service) ExistingSubmission(userID, application, key, fingerprint string) (*SubmitReceipt, error) {
	existing, found, err := s.submissions.SubmissionByKey(userID, application, strings.TrimSpace(key))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	if err := IdempotencyReplay(existing.Fingerprint, fingerprint); err != nil {
		return nil, err
	}
	snapshot, err := s.snapshot(userID, existing.TaskID)
	if err != nil {
		return nil, err
	}
	return &SubmitReceipt{Snapshot: snapshot, Replayed: true}, nil
}

// Task 读取经平台提交、且属于调用者的任务快照；其他任务一律按不存在处理。
func (s *Service) Task(_ context.Context, caller Caller, taskID string) (TaskSnapshot, error) {
	if err := RequireCaller(caller); err != nil {
		return TaskSnapshot{}, err
	}
	return s.snapshot(caller.UserID, strings.TrimSpace(taskID))
}

func (s *Service) snapshot(userID, taskID string) (TaskSnapshot, error) {
	submission, found, err := s.submissions.SubmissionForTask(userID, taskID)
	if err != nil {
		return TaskSnapshot{}, err
	}
	if !found {
		return TaskSnapshot{}, NewError(CodeNotFound, "任务不存在")
	}
	// 先读 revision 再读状态：状态只会比 revision 新，不会更旧。之后任何状态变化都会产生比它大的事件，
	// 消费者从这个 revision 续读一定能看到；反过来读会把旧状态配上新 revision，让续读永久错过终态。
	revision, err := s.tasks.Revision(taskID)
	if err != nil {
		return TaskSnapshot{}, err
	}
	facts, found, err := s.tasks.FactsForUser(userID, taskID)
	if err != nil {
		return TaskSnapshot{}, err
	}
	if !found {
		return TaskSnapshot{}, NewError(CodeNotFound, "任务不存在")
	}
	var order *BillingFacts
	if facts.BillingOrderID != "" {
		billing, ok, billingErr := s.tasks.BillingOrder(facts.BillingOrderID)
		if billingErr != nil {
			return TaskSnapshot{}, billingErr
		}
		if ok {
			order = &billing
		}
	}
	return SnapshotFor(submission, facts, order, revision), nil
}

// Events 按任务或业务归属读取一页事件，游标早于清理水位时要求先重新同步快照。
func (s *Service) Events(_ context.Context, caller Caller, query EventQuery) (EventPage, error) {
	if err := RequireCaller(caller); err != nil {
		return EventPage{}, err
	}
	after, err := parseCursor(query.After)
	if err != nil {
		return EventPage{}, err
	}
	scope := EventScope{UserID: caller.UserID, TaskID: strings.TrimSpace(query.TaskID), After: after, Limit: query.Limit}
	if scope.TaskID == "" {
		if scope.Application, err = NormalizeApplication(query.Application); err != nil {
			return EventPage{}, NewError(CodeInvalidRequest, "按任务或 application 读取事件")
		}
		scope.ProjectID = strings.TrimSpace(query.ProjectID)
	}
	if scope.Limit <= 0 || scope.Limit > MaxEventPageLimit {
		scope.Limit = MaxEventPageLimit
	}
	current, prunedBefore, err := s.events.Watermarks()
	if err != nil {
		return EventPage{}, err
	}
	// 游标早于清理水位（含从头读取的 0）：中间的事件可能已删除，消费者必须先读快照，再从当前游标继续。
	// 正常订阅以快照的 revision 作为起始游标，不需要从 0 读。
	if after < prunedBefore {
		return resyncPage(current), nil
	}
	rows, err := s.events.Events(scope)
	if err != nil {
		return EventPage{}, err
	}
	// 清理可能发生在两次读取之间：读完事件后再看一次水位，越过了起始游标就说明这一页可能缺事件。
	current, prunedBefore, err = s.events.Watermarks()
	if err != nil {
		return EventPage{}, err
	}
	if after < prunedBefore {
		return resyncPage(current), nil
	}
	page := EventPage{Events: make([]TaskEvent, 0, len(rows)), NextCursor: strconv.FormatInt(after, 10)}
	for _, row := range rows {
		page.Events = append(page.Events, TaskEventFor(row))
		page.NextCursor = strconv.FormatInt(row.Position, 10)
	}
	return page, nil
}

func resyncPage(current int64) EventPage {
	return EventPage{Events: []TaskEvent{}, NextCursor: strconv.FormatInt(current, 10), ResyncRequired: true}
}

func parseCursor(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	cursor, err := strconv.ParseInt(value, 10, 64)
	if err != nil || cursor < 0 {
		return 0, NewError(CodeInvalidRequest, "事件游标无效")
	}
	return cursor, nil
}

// Cancel 取消尚未提交上游的任务。
func (s *Service) Cancel(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error) {
	return s.runAction(ctx, caller, taskID, ActionCancel)
}

// Retry 在任务终态且费用无需人工核对时重新提交。
func (s *Service) Retry(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error) {
	return s.runAction(ctx, caller, taskID, ActionRetry)
}

// RecoverMedia 重新交付上游已成功、但作品转存失败的任务。
func (s *Service) RecoverMedia(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error) {
	return s.runAction(ctx, caller, taskID, ActionRecoverMedia)
}

// runAction 先按快照的允许动作拒绝，再交给任务控制面；控制面仍做最终校验。
func (s *Service) runAction(ctx context.Context, caller Caller, taskID string, action Action) (TaskSnapshot, error) {
	if err := RequireCaller(caller); err != nil {
		return TaskSnapshot{}, err
	}
	taskID = strings.TrimSpace(taskID)
	snapshot, err := s.snapshot(caller.UserID, taskID)
	if err != nil {
		return TaskSnapshot{}, err
	}
	if !snapshot.Allows(action) {
		code := CodeActionNotAllowed
		if action == ActionRetry && snapshot.Billing.Status == BillingPendingReview {
			code = CodeBillingPendingReview
		}
		return TaskSnapshot{}, NewError(code, "任务当前不允许该操作")
	}
	if err := s.applyAction(ctx, caller.UserID, taskID, action); err != nil {
		return TaskSnapshot{}, err
	}
	return s.snapshot(caller.UserID, taskID)
}

func (s *Service) applyAction(ctx context.Context, userID, taskID string, action Action) error {
	switch action {
	case ActionCancel:
		return s.control.Cancel(ctx, userID, taskID)
	case ActionRetry:
		if err := s.control.Retry(ctx, userID, taskID); err != nil {
			return err
		}
		s.control.WakeDispatcher()
		return nil
	case ActionRecoverMedia:
		if err := s.control.RecoverMedia(ctx, userID, taskID); err != nil {
			return err
		}
		s.control.WakeDispatcher()
		return nil
	default:
		return NewError(CodeActionNotAllowed, "任务当前不允许该操作")
	}
}

// Balance 返回当前用户的可用与冻结额度。
func (s *Service) Balance(_ context.Context, caller Caller) (CreditBalance, error) {
	if err := RequireCaller(caller); err != nil {
		return CreditBalance{}, err
	}
	return s.accounts.Balance(caller.UserID)
}

// BillingAggregate 按业务归属汇总费用；application 必须先登记。
func (s *Service) BillingAggregate(_ context.Context, caller Caller, business BusinessRef) (BillingAggregate, error) {
	if err := RequireCaller(caller); err != nil {
		return BillingAggregate{}, err
	}
	application, err := NormalizeApplication(business.Application)
	if err != nil {
		return BillingAggregate{}, err
	}
	return s.accounts.BillingAggregate(caller.UserID, application, strings.TrimSpace(business.ProjectID))
}
