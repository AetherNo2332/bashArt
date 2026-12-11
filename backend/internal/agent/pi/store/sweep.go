// Package store binds Pi worker recovery sweeps to repository persistence.
// Sweep rules stay in the parent pi package; this package only supplies the
// persistence seams and the composition root's failure callbacks.
package store

import (
	"time"

	"yingce/backend/internal/agent/pi"
	runliestore "yingce/backend/internal/agent/runlife/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	stalledLeasePeriods = 6
	sweepBatchLimit     = 50
	unclaimedRunTimeout = 30 * time.Minute

	stalledReason    = "pi_worker_stalled"
	stalledMessage   = "Pi worker 长时间未推进本轮（租约过期且无进展），已停止；请检查 agent 服务日志后重试"
	unclaimedReason  = "pi_worker_unavailable"
	unclaimedMessage = "本轮长时间没有 Pi worker 领取，已停止；请确认 agent 服务已启动且 CANVAS_AGENT_INTERNAL_TOKEN 与后端一致，然后重试"
)

// RecoverySweeper adapts the composition root's recovery hooks to the pi
// recovery sweep. It holds no Host and never imports bootstrap.
type RecoverySweeper struct {
	Repo     *repository.Repository
	Control  runliestore.ControlMutator
	Fail     func(*model.CloudAgentExecution, string, string) error
	Conflict func(error) bool
}

// SweepRecoveries terminates worker recoveries whose budget is exhausted.
func (s RecoverySweeper) SweepRecoveries() (int, error) {
	if s.Repo == nil || s.Fail == nil || s.Conflict == nil {
		return 0, pi.ErrRuntimeUnavailable
	}
	return pi.SweepRecoveries(recoverySweepPort{sweeper: s})
}

// recoverySweepPort supplies the port method shape: a struct cannot declare a
// field and a method with the same name, and Fail/Conflict stay injectable.
type recoverySweepPort struct{ sweeper RecoverySweeper }

var _ pi.RecoverySweepPort = recoverySweepPort{}

func (p recoverySweepPort) Runs(after string, limit int) ([]model.CloudAgentExecution, error) {
	return p.sweeper.Repo.WorkerRecoveryRuns(after, limit)
}

func (p recoverySweepPort) Protected(run model.CloudAgentExecution) (bool, error) {
	return p.sweeper.Repo.WorkerRecoveryProtectedWait(run)
}

func (p recoverySweepPort) Mutate(run model.CloudAgentExecution, apply func(*model.CloudAgentExecution) error) error {
	return p.sweeper.Control.MutateControl(run.UserID, run.ID, run.Revision, apply)
}

func (p recoverySweepPort) Fail(run *model.CloudAgentExecution, reason, message string) error {
	return p.sweeper.Fail(run, reason, message)
}

func (p recoverySweepPort) Conflict(err error) bool { return p.sweeper.Conflict(err) }

// StalledSweeper terminates Pi runs whose lease lapsed or that no worker ever
// claimed. These are full agent writes: the failure path decodes the runtime
// checkpoint and saves it with the terminal event.
type StalledSweeper struct {
	Repo     *repository.Repository
	Fail     func(*model.CloudAgentExecution, string, string) error
	Conflict func(error) bool
}

func (s StalledSweeper) SweepStalled() (int, error) {
	if err := s.available(); err != nil {
		return 0, err
	}
	cutoff := time.Now().UTC().Add(-stalledLeasePeriods * pi.LeaseDuration)
	runs, err := s.Repo.StalledPiAgentRuns(cutoff, sweepBatchLimit)
	if err != nil {
		return 0, err
	}
	return pi.SweepStalled(stalledSweepPort{sweeper: s}, runs, stalledReason, stalledMessage)
}

func (s StalledSweeper) SweepUnclaimed() (int, error) {
	if err := s.available(); err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-unclaimedRunTimeout)
	runs, err := s.Repo.UnclaimedPiAgentRuns(cutoff, sweepBatchLimit)
	if err != nil {
		return 0, err
	}
	return pi.SweepStalled(stalledSweepPort{sweeper: s}, runs, unclaimedReason, unclaimedMessage)
}

func (s StalledSweeper) available() error {
	if s.Repo == nil || s.Fail == nil || s.Conflict == nil {
		return pi.ErrRuntimeUnavailable
	}
	return nil
}

// stalledSweepPort supplies the port method shape without losing the injectable
// failure callback; Mutate stays a full agent write, never control-only.
type stalledSweepPort struct{ sweeper StalledSweeper }

var _ pi.StalledSweepPort = stalledSweepPort{}

func (p stalledSweepPort) Mutate(run model.CloudAgentExecution, apply func(*model.CloudAgentExecution) error) error {
	return p.sweeper.Repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return apply(current)
	})
}

func (p stalledSweepPort) Fail(run *model.CloudAgentExecution, reason, message string) error {
	return p.sweeper.Fail(run, reason, message)
}

func (p stalledSweepPort) Conflict(err error) bool { return p.sweeper.Conflict(err) }

// WorkerRecoverySweeper joins both sweep owners for the watchdog binding.
type WorkerRecoverySweeper struct {
	Recoveries RecoverySweeper
	Stalled    StalledSweeper
}

// SweepOwner is the narrow watchdog surface; each sweep keeps its own
// persistence semantics behind it.
type SweepOwner interface {
	SweepRecoveries() (int, error)
	SweepStalled() (int, error)
	SweepUnclaimed() (int, error)
}

var _ SweepOwner = WorkerRecoverySweeper{}

func (s WorkerRecoverySweeper) SweepRecoveries() (int, error) { return s.Recoveries.SweepRecoveries() }
func (s WorkerRecoverySweeper) SweepStalled() (int, error)    { return s.Stalled.SweepStalled() }
func (s WorkerRecoverySweeper) SweepUnclaimed() (int, error)  { return s.Stalled.SweepUnclaimed() }
