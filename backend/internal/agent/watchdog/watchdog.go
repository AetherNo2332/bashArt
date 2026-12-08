// Package watchdog runs the Agent maintenance loop and owns the lease rules it
// relies on. Sweep implementations are injected as narrow ports by the service;
// this package has no persistence, transport or product-domain dependency.
package watchdog

import (
	"context"
	"log"
	"time"
)

// Sweeper is the periodic maintenance surface. Each call returns how many rows
// it settled; implementations must be idempotent because a crash or restart can
// replay the same sweep.
type Sweeper interface {
	SweepRetiredSubagentRuns(ctx context.Context) (int, error)
	SweepWorkerRecoveries() (int, error)
	SweepStalledRuns() (int, error)
	SweepUnclaimedRuns() (int, error)
	SettleGenerations() (int, error)
	DrainCleanups() (int, error)
}

// Loop is the Agent watchdog. Interval defaults to one minute; Draining pauses
// sweeps without stopping the loop so a graceful shutdown keeps its tick.
type Loop struct {
	Sweeper  Sweeper
	Interval time.Duration
	Draining func() bool
	Logf     func(format string, args ...any)
}

// Run executes one sweep immediately and then on every interval until the
// context is cancelled.
func (loop Loop) Run(ctx context.Context) {
	if loop.Sweeper == nil {
		return
	}
	interval := loop.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if loop.Draining == nil || !loop.Draining() {
			loop.sweep(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (loop Loop) sweep(ctx context.Context) {
	logf := loop.Logf
	if logf == nil {
		logf = log.Printf
	}
	if _, err := loop.Sweeper.SweepRetiredSubagentRuns(ctx); err != nil {
		logf("retired subagent cleanup: %v", err)
	}
	if _, err := loop.Sweeper.SweepWorkerRecoveries(); err != nil {
		logf("pi recovery sweep: %v", err)
	}
	if swept, err := loop.Sweeper.SweepStalledRuns(); err != nil {
		logf("pi stalled sweep: %v", err)
	} else if swept > 0 {
		logf("pi stalled sweep: terminated %d run(s)", swept)
	}
	// 从未被领取的运行是部署可用性问题（没起 agent / token 不一致 / 容器在重建），
	// 与 worker 崩溃语义不同，所以用更长阈值与独立原因分开清扫。
	if swept, err := loop.Sweeper.SweepUnclaimedRuns(); err != nil {
		logf("pi unclaimed sweep: %v", err)
	} else if swept > 0 {
		logf("pi unclaimed sweep: terminated %d run(s)", swept)
	}
	// 生成是异步的：运行即便已结束或取消，生成照常完成并写回画布。
	if settled, err := loop.Sweeper.SettleGenerations(); err != nil {
		logf("pi generation settle: %v", err)
	} else if settled > 0 {
		logf("pi generation settle: %d run(s)", settled)
	}
	// 清扫只写终态与 CleanupPending；退预留、取消子任务、释放租约在这里补做，
	// 否则看门狗停掉的运行会把占位预留冻在账上。
	if cleaned, err := loop.Sweeper.DrainCleanups(); err != nil {
		logf("pi cleanup drain: %v", err)
	} else if cleaned > 0 {
		logf("pi cleanup drain: finished %d run(s)", cleaned)
	}
}

// LeaseUsable reports whether a claimed run still owns a live lease. A missing
// owner or expiry fails closed; an expiry exactly at now is still usable.
func LeaseUsable(owner string, expiresAt *time.Time, now time.Time) bool {
	return owner != "" && expiresAt != nil && !expiresAt.Before(now)
}
