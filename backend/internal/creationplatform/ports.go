package creationplatform

import "context"

// Caller 是受信任调用上下文注入的身份。HTTP 适配层从登录会话得到 UserID；
// Go 业务编排（短剧调度器等）使用业务对象的所有者。身份从不来自请求体或 BusinessRef。
type Caller struct {
	UserID string
}

// Platform 是业务共用的能力入口。HTTP 处理器与 Go 编排调用同一实现，不存在第二条执行路径。
type Platform interface {
	Models(ctx context.Context, caller Caller, capability Capability) (ModelCatalog, error)
	Quote(ctx context.Context, caller Caller, req GenerationRequest) (Quote, error)
	Submit(ctx context.Context, caller Caller, req GenerationRequest) (SubmitReceipt, error)
	Task(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error)
	Events(ctx context.Context, caller Caller, query EventQuery) (EventPage, error)
	Cancel(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error)
	Retry(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error)
	RecoverMedia(ctx context.Context, caller Caller, taskID string) (TaskSnapshot, error)
	Balance(ctx context.Context, caller Caller) (CreditBalance, error)
	BillingAggregate(ctx context.Context, caller Caller, business BusinessRef) (BillingAggregate, error)
}

// 以下端口把平台与持久化、任务控制面隔开。实现由组合根提供，本包不导入
// repository、database 或 app；查询一律带调用者身份，由实现负责按用户过滤。
// 第二个返回值表示记录是否存在，不存在不是错误。

// SubmissionStore 读取幂等提交记录。
type SubmissionStore interface {
	SubmissionForTask(userID, taskID string) (SubmissionFacts, bool, error)
	SubmissionByKey(userID, application, key string) (SubmissionFacts, bool, error)
}

// TaskStore 读取任务与费用事实。Revision 必须单调递增，供事件消费者丢弃旧状态。
type TaskStore interface {
	Revision(taskID string) (int64, error)
	FactsForUser(userID, taskID string) (TaskFacts, bool, error)
	BillingOrder(orderID string) (BillingFacts, bool, error)
}

// EventScope 是事件读取范围；TaskID 与 Application 至少给一个。
type EventScope struct {
	UserID      string
	TaskID      string
	Application string
	ProjectID   string
	After       int64
	Limit       int
}

// EventStore 读取事件与清理水位。Watermarks 返回当前游标与已清理水位。
type EventStore interface {
	Watermarks() (current, prunedBefore int64, err error)
	Events(scope EventScope) ([]EventFacts, error)
}

// TaskControl 是任务控制面的窄端口：只暴露合同允许的动作，不暴露状态机。
// 实现仍做最终校验（状态可能在快照与执行之间变化），拒绝时返回合同错误。
type TaskControl interface {
	Cancel(ctx context.Context, userID, taskID string) error
	Retry(ctx context.Context, userID, taskID string) error
	RecoverMedia(ctx context.Context, userID, taskID string) error
	WakeDispatcher()
}

// AccountStore 读取额度与按业务归属的费用汇总。
type AccountStore interface {
	Balance(userID string) (CreditBalance, error)
	BillingAggregate(userID, application, projectID string) (BillingAggregate, error)
}
