package pi

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type WorkerRecoveryRequest struct {
	Revision     int64  `json:"revision"`
	Class        string `json:"class"`
	Operation    string `json:"operation"`
	TaskID       string `json:"taskId,omitempty"`
	CallID       string `json:"callId,omitempty"`
	HTTPStatus   int    `json:"httpStatus,omitempty"`
	RetryAfterMS int64  `json:"retryAfterMs,omitempty"`
}
type WorkerRecoveryView struct {
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextRecoveryAt *time.Time `json:"nextRecoveryAt,omitempty"`
}

// Control mutations preserve the caller's original transaction and lease fence.
type WorkerRecoveryPort interface {
	ReadControl(string, string) (*model.CloudAgentExecution, error)
	SessionLease(string, string) (*model.CloudAgentPiSession, error)
	VerifyLease(string, string, string) error
	VerifyStep(*model.CloudAgentExecution, WorkerRecoveryRequest) error
	Mutate(string, string, int64, func(*model.CloudAgentExecution, RecoveryTransaction) error) error
}
type RecoveryTransaction interface {
	SetLease(*model.CloudAgentExecution, string, int64, time.Time) error
	Event(*model.CloudAgentExecution, string, json.RawMessage) error
}

func RecoveryView(run *model.CloudAgentExecution) *WorkerRecoveryView {
	return &WorkerRecoveryView{run.RecoveryStatus, run.RecoveryAttempts, run.NextRecoveryAt}
}
func RecoveryBusinessIdentity(taskID, callID string) string {
	if callID != "" {
		return "call:" + callID
	}
	if taskID != "" {
		return "task:" + taskID
	}
	return "run"
}
func ValidateWorkerRecovery(input WorkerRecoveryRequest) error {
	switch input.Class {
	case "network", "http_5xx", "timeout", "rate_limited", "conflict", "result_unknown":
	default:
		return kernel.BadAuthRequest("未知 worker 恢复分类")
	}
	switch input.Operation {
	case "snapshot", "control", "checkpoint", "model", "tool", "phase", "renew", "compaction":
	default:
		return kernel.BadAuthRequest("未知 worker 恢复操作")
	}
	if input.Revision < 1 || input.RetryAfterMS < 0 || input.RetryAfterMS > 24*60*60*1000 || len(input.TaskID) > 80 || len(input.CallID) > 160 {
		return kernel.BadAuthRequest("无效 worker 恢复参数")
	}
	return nil
}
func WorkerRecovery(port WorkerRecoveryPort, userID, runID, owner string, input WorkerRecoveryRequest) (*WorkerRecoveryView, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	if err := ValidateWorkerRecovery(input); err != nil {
		return nil, err
	}
	worker, epoch, hasEpoch, err := ParseLeaseOwner(owner)
	if err != nil || !hasEpoch {
		return nil, kernel.AgentLeaseLost("恢复上报必须携带租约 epoch")
	}
	run, err := port.ReadControl(userID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, kernel.AgentLeaseLost("恢复上报租约已失效")
	}
	if err := verifyRecoverySession(port, run, userID, worker, epoch); err != nil {
		return nil, err
	}
	identity := strings.Join([]string{input.Operation, input.TaskID, input.CallID}, ":")
	if run.RecoveryLastEpoch == epoch && run.RecoveryOperationID == identity && run.RecoveryClass == input.Class {
		return RecoveryView(run), nil
	}
	if agentruntime.TerminalStatus(run.Status) {
		return RecoveryView(run), nil
	}
	if err := port.VerifyLease(userID, runID, owner); err != nil {
		return nil, err
	}
	if run.Revision != input.Revision {
		return nil, kernel.NewAppError(409, "恢复上报 revision 已变化，请重新读取")
	}
	if err := port.VerifyStep(run, input); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if err := port.Mutate(userID, runID, run.Revision, func(current *model.CloudAgentExecution, tx RecoveryTransaction) error {
		return RecordWorkerRecovery(current, tx, input, worker, epoch, identity, now)
	}); err != nil {
		return nil, err
	}
	run, err = port.ReadControl(userID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, kernel.AgentLeaseLost("恢复运行不可用")
	}
	return RecoveryView(run), nil
}
func verifyRecoverySession(port WorkerRecoveryPort, run *model.CloudAgentExecution, userID, worker string, epoch int64) error {
	session, err := port.SessionLease(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil || session == nil || session.LeaseEpoch != epoch || run.LeaseOwner != worker || run.Engine != "pi" {
		return kernel.AgentLeaseLost("恢复上报租约已失效")
	}
	return nil
}
func RecordWorkerRecovery(current *model.CloudAgentExecution, tx RecoveryTransaction, input WorkerRecoveryRequest, worker string, epoch int64, identity string, now time.Time) error {
	if current == nil || missingPort(tx) {
		return kernel.Forbidden("Pi recovery transaction is unavailable")
	}
	if current.LeaseOwner != worker {
		return kernel.AgentLeaseLost("恢复上报租约已失效")
	}
	if err := recordRecoveryBudget(current, input, epoch, identity, now); err != nil {
		return err
	}
	if input.Class == "result_unknown" {
		return FailWorkerRecovery(tx, current, "pi_worker_result_unknown", "本轮操作结果无法确认，已停止，请核对原任务或画布后重试")
	}
	if current.WorkerRecoveryExhausted(now) {
		return FailWorkerRecovery(tx, current, "pi_worker_recovery_exhausted", "Pi worker 恢复次数或时间已耗尽，本轮已停止，请重试")
	}
	return ScheduleWorkerRecovery(current, tx, input, worker, epoch, now)
}
func recordRecoveryBudget(current *model.CloudAgentExecution, input WorkerRecoveryRequest, epoch int64, identity string, now time.Time) error {
	budgets := map[string]int{}
	if current.RecoveryOperationBudgets != "" {
		if err := json.Unmarshal([]byte(current.RecoveryOperationBudgets), &budgets); err != nil {
			return err
		}
	}
	if budgets == nil {
		budgets = map[string]int{}
	}
	business := RecoveryBusinessIdentity(input.TaskID, input.CallID)
	if previous := RecoveryBusinessIdentity(current.RecoveryTaskID, current.RecoveryCallID); current.RecoveryOperationID != "" && budgets[previous] < current.RecoveryOperationAttempts {
		budgets[previous] = current.RecoveryOperationAttempts
	}
	budgets[business]++
	body, err := json.Marshal(budgets)
	if err != nil {
		return err
	}
	current.RecoveryOperationBudgets = string(body)
	current.RecoveryAttempts++
	current.RecoveryOperationAttempts = budgets[business]
	current.RecoveryLastEpoch = epoch
	current.RecoveryOperationID = identity
	current.RecoveryTaskID = input.TaskID
	current.RecoveryCallID = input.CallID
	current.RecoveryClass = input.Class
	current.LastErrorReason = input.Class
	if current.RecoveryStartedAt == nil {
		current.RecoveryStartedAt = &now
	}
	return nil
}
func recoveryEvent(tx RecoveryTransaction, current *model.CloudAgentExecution, kind string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return tx.Event(current, kind, raw)
}
func FailWorkerRecovery(tx RecoveryTransaction, current *model.CloudAgentExecution, reason, message string) error {
	if missingPort(tx) || current == nil {
		return kernel.Forbidden("Pi recovery transaction is unavailable")
	}
	current.Status = "failed"
	current.CleanupPending = true
	current.FailureMessage = message
	current.RecoveryStatus = "exhausted"
	current.NextRecoveryAt = nil
	if reason == "pi_worker_result_unknown" {
		current.RecoveryStatus = "needs_review"
	}
	if err := recoveryEvent(tx, current, "worker_recovery_exhausted", struct {
		Reason   string `json:"reason"`
		Attempts int    `json:"attempts"`
	}{reason, current.RecoveryAttempts}); err != nil {
		return err
	}
	return recoveryEvent(tx, current, "run_failed", struct {
		Text   string `json:"text"`
		Reason string `json:"reason"`
	}{message, reason})
}
func ScheduleWorkerRecovery(current *model.CloudAgentExecution, tx RecoveryTransaction, input WorkerRecoveryRequest, worker string, epoch int64, now time.Time) error {
	if missingPort(tx) || current == nil || current.RecoveryStartedAt == nil {
		return kernel.Forbidden("Pi recovery transaction is unavailable")
	}
	delay := time.Second * time.Duration(1<<min(current.RecoveryAttempts-1, 4))
	delay += time.Duration(rand.Int64N(int64(delay)/4 + 1))
	delay = min(delay, 30*time.Second)
	delay = max(delay, time.Duration(input.RetryAfterMS)*time.Millisecond)
	next := now.Add(delay)
	if !next.Before(current.RecoveryStartedAt.Add(model.AgentWorkerRecoveryWindow)) {
		return FailWorkerRecovery(tx, current, "pi_worker_recovery_exhausted", "等待恢复超过本轮恢复期限，已停止，请重试")
	}
	if err := tx.SetLease(current, worker, epoch, next); err != nil {
		return err
	}
	current.NextRecoveryAt = &next
	current.LeaseExpiresAt = &next
	current.RecoveryStatus = "scheduled"
	current.RuntimePhase = "waiting_resource"
	current.WaitKind = "worker_recovery"
	current.WaitReason = "worker 连接异常，等待恢复"
	return recoveryEvent(tx, current, "worker_recovery_scheduled", struct {
		Text      string    `json:"text"`
		Class     string    `json:"class"`
		Operation string    `json:"operation"`
		Attempts  int       `json:"attempts"`
		Next      time.Time `json:"nextRecoveryAt"`
	}{current.WaitReason, input.Class, input.Operation, current.RecoveryAttempts, next})
}
