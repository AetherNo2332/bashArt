package app

import (
	"context"
	"time"

	"yingce/backend/internal/agent/watchdog"
)

// agentWatchdogSweeper adapts the service's recovery methods to the generic
// watchdog loop. Each sweep stays owned by its domain file; this type only wires
// the method set.
type agentWatchdogSweeper struct{ service *Service }

func (sweeper agentWatchdogSweeper) SweepRetiredSubagentRuns(ctx context.Context) (int, error) {
	return sweeper.service.SweepRetiredSubagentRuns(ctx)
}
func (sweeper agentWatchdogSweeper) SweepWorkerRecoveries() (int, error) {
	return sweeper.service.SweepWorkerRecoveries()
}
func (sweeper agentWatchdogSweeper) SweepStalledRuns() (int, error) {
	return sweeper.service.SweepStalledPiAgentRuns()
}
func (sweeper agentWatchdogSweeper) SweepUnclaimedRuns() (int, error) {
	return sweeper.service.SweepUnclaimedPiAgentRuns()
}
func (sweeper agentWatchdogSweeper) SettleGenerations() (int, error) {
	return sweeper.service.SettlePendingCloudAgentGenerations()
}
func (sweeper agentWatchdogSweeper) DrainCleanups() (int, error) {
	return sweeper.service.DrainPendingPiAgentCleanups()
}

// startAgentWatchdog 起 Pi 运行的看门狗。Agent 循环由 agent/ 里的独立 Node
// worker 领取 engine=pi 的运行；worker 崩溃或配置错误时，运行会被反复领取却
// 永远不终结，前端表现为"Agent 输出完了却一直运行中"。这里定期收敛这些运行。
func (s *Service) startAgentWatchdog() {
	s.runWorkerLoop(func(ctx context.Context) {
		watchdog.Loop{Sweeper: agentWatchdogSweeper{service: s}, Interval: 60 * time.Second, Draining: s.IsDraining}.Run(ctx)
	})
}
