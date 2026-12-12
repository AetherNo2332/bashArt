package pi

import (
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

type RecoverySweepPort interface {
	Runs(string, int) ([]model.CloudAgentExecution, error)
	Protected(model.CloudAgentExecution) (bool, error)
	Mutate(model.CloudAgentExecution, func(*model.CloudAgentExecution) error) error
	Fail(*model.CloudAgentExecution, string, string) error
	Conflict(error) bool
}

func SweepRecoveries(port RecoverySweepPort) (int, error) {
	if missingPort(port) {
		return 0, ErrRuntimeUnavailable
	}
	count := 0
	now := time.Now()
	after := ""
	for {
		runs, err := port.Runs(after, 100)
		if err != nil {
			return count, err
		}
		for _, run := range runs {
			after = run.ID
			if !run.WorkerRecoveryExhausted(now) {
				continue
			}
			protected, err := port.Protected(run)
			if err != nil {
				return count, err
			}
			if recoveryProtected(run, protected) {
				continue
			}
			err = port.Mutate(run, func(current *model.CloudAgentExecution) error {
				if agentruntime.TerminalStatus(current.Status) || !current.WorkerRecoveryExhausted(time.Now()) {
					return nil
				}
				return port.Fail(current, "pi_worker_recovery_exhausted", "Pi worker 长时间未能恢复，本轮已停止，请重试")
			})
			if port.Conflict(err) {
				continue
			}
			if err != nil {
				return count, err
			}
			count++
		}
		if len(runs) < 100 {
			return count, nil
		}
	}
}
func recoveryProtected(run model.CloudAgentExecution, protected bool) bool {
	return protected && run.RecoveryAttempts < model.AgentWorkerRecoveryLimit && run.RecoveryOperationAttempts < model.AgentWorkerRecoveryLimit
}
func RecoveryTakeoverExhausted(run model.CloudAgentExecution, protected bool, now time.Time) bool {
	return run.WorkerRecoveryExhausted(now) && !recoveryProtected(run, protected)
}

type StalledSweepPort interface {
	Mutate(model.CloudAgentExecution, func(*model.CloudAgentExecution) error) error
	Fail(*model.CloudAgentExecution, string, string) error
	Conflict(error) bool
}

func SweepStalled(port StalledSweepPort, runs []model.CloudAgentExecution, reason, message string) (int, error) {
	if missingPort(port) {
		return 0, ErrRuntimeUnavailable
	}
	count := 0
	for _, run := range runs {
		if agentruntime.TerminalStatus(run.Status) {
			continue
		}
		err := port.Mutate(run, func(current *model.CloudAgentExecution) error { return port.Fail(current, reason, message) })
		if port.Conflict(err) {
			continue
		}
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}
