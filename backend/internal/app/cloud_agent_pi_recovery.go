package app

import (
	"errors"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const piAgentLeaseDuration = pi.LeaseDuration

func (s *Service) ClaimPiAgent(owner string) (*PiAgentSnapshot, error) {
	return s.claimPiAgent(owner, "")
}

func (s *Service) ClaimPiAgentForWorker(owner, userScope string) (*PiAgentSnapshot, error) {
	return s.claimPiAgent(owner, userScope)
}

func (s *Service) claimPiAgent(owner, userScope string) (*PiAgentSnapshot, error) {
	if owner == "" {
		return nil, kernel.BadAuthRequest("Pi worker ID is required")
	}
	policy, err := s.AgentSchedulerConfig()
	if err != nil {
		return nil, err
	}
	run, err := s.repo.ClaimPiAgentFair(owner, time.Now().UTC().Add(piAgentLeaseDuration), policy, userScope)
	if err != nil || run == nil {
		return nil, err
	}
	if retiredSubagentExecutionError(run) != nil {
		return nil, s.stopRetiredSubagentRun(run)
	}
	protected, err := s.repo.WorkerRecoveryProtectedWait(*run)
	if err != nil {
		return nil, err
	}
	if run.WorkerRecoveryExhausted(time.Now()) && (!protected || run.RecoveryAttempts >= model.AgentWorkerRecoveryLimit || run.RecoveryOperationAttempts >= model.AgentWorkerRecoveryLimit) {
		err = s.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return failWorkerRecovery(current, "pi_worker_recovery_exhausted", "Pi worker 连续接管仍无进展，本轮已停止，请重试")
		})
		return nil, err
	}
	return s.piAgentSnapshot(run)
}

func (s *Service) RenewPiAgentLease(userID, runID, owner string) error {
	run, err := s.piAgentLeaseRow(userID, runID, owner, false)
	if err != nil {
		if _, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner); terminal {
			return nil
		}
		return err
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil
	}
	workerID, epoch, _, err := pi.ParseLeaseOwner(owner)
	if err != nil {
		return kernel.AgentLeaseLost("Pi Agent 运行租约无效")
	}
	ok, err := s.repo.RenewPiAgentLease(userID, runID, workerID, epoch, time.Now().UTC().Add(piAgentLeaseDuration))
	if err != nil {
		return err
	}
	if !ok {
		if _, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner); terminal {
			return nil
		}
		return kernel.AgentLeaseLost("Pi Agent 运行租约已失效")
	}
	return nil
}

func (s *Service) piAgentLeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, error) {
	return s.piAgentLeaseRow(userID, runID, owner, true)
}

func (s *Service) piAgentLeaseRow(userID, runID, owner string, hydrate bool) (*model.CloudAgentExecution, error) {
	run, err := s.repo.CloudAgentControlRow(userID, runID)
	if hydrate {
		run, err = s.repo.CloudAgent(userID, runID)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if err != nil {
		return nil, err
	}
	if hydrate {
		if retiredErr := retiredSubagentExecutionError(run); retiredErr != nil {
			if stopErr := s.stopRetiredSubagentRun(run); stopErr != nil {
				return nil, stopErr
			}
			return nil, retiredErr
		}
	}
	workerID, expectedEpoch, hasEpoch, tokenErr := pi.ParseLeaseOwner(owner)
	if tokenErr != nil || run.Engine != "pi" || run.LeaseOwner != workerID || run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(time.Now()) {
		return nil, kernel.AgentLeaseLost("Pi Agent 运行租约无效")
	}
	session, err := s.repo.CloudAgentPiLease(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil || session.ActiveRunID != runID || session.LeaseOwner != workerID || session.LeaseExpiresAt == nil || !session.LeaseExpiresAt.After(time.Now()) || (hasEpoch && session.LeaseEpoch != expectedEpoch) {
		return nil, kernel.AgentLeaseLost("Pi Agent 会话租约已失效")
	}
	return run, nil
}

// Compatibility for scheduler/principal/worker-recovery callers outside this slice.
func parsePiAgentLeaseOwner(owner string) (string, int64, bool, error) {
	return pi.ParseLeaseOwner(owner)
}

// Terminal transitions release their session lease. These idempotent worker
// callbacks may already be in flight when that happens; a user-scoped lookup
// is safe here because the fallback never mutates an active run.
func (s *Service) piTerminalRunAfterLeaseFailure(userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	run, err := s.repo.CloudAgent(userID, runID)
	workerID, expectedEpoch, hasEpoch, ownerErr := pi.ParseLeaseOwner(owner)
	if err != nil || ownerErr != nil || run.Engine != "pi" || run.LeaseOwner != workerID || !cloudAgentRunTerminal(run.Status) {
		return nil, false
	}
	conversationID := kernel.FirstNonEmpty(run.ConversationID, run.ID)
	session, _, sessionErr := s.repo.CloudAgentPiSession(userID, conversationID)
	if sessionErr != nil || (hasEpoch && session.LeaseEpoch != expectedEpoch) {
		return nil, false
	}
	return run, true
}

// piStalledLeasePeriods 是"多久没进展就判定 worker 已死"的租约倍数。留出足够余量，
// 避免把正常的慢步骤（长模型调用、等待审批）误判为停滞。
const piStalledLeasePeriods = 6

// piUnclaimedRunTimeout 是"从未被任何 worker 领取"的运行在被判失败前的等待时间。
//
// 与 piStalledLeasePeriods 分开，是因为两者的语义完全不同：
//   - 租约过期 = worker 领取后失联，4.5 分钟内就能确定；
//   - 从未领取 = 根本没有 worker（未部署、token 未配置、容器在重启/重建镜像），
//     这是**部署状态**而不是崩溃。本地镜像重建实测要几分钟，重启也可能更久，
//     用 4.5 分钟会误杀，用 30 分钟既容忍重启又能让配置错误在可接受时间内暴露。
//
// 为什么不干脆让它永远排队：前端把 queued 与 running 渲染成同一种"运行中"，
// 永远排队就等于重现"Agent 一直显示运行中"——那正是看门狗存在的理由。
const piUnclaimedRunTimeout = 30 * time.Minute

// SweepStalledPiAgentRuns 终结"已领取但租约早已过期、无人推进"的 Pi 运行。
//
// 为什么必须有它：ClaimPiAgent 只靠 lease_expires_at 让运行被反复领取。当 worker
// 崩溃或配置错误（例如启动期校验失败）时，它会每 45 秒领回来、立刻失败、再等过期，
// 无限重复，而运行没有任何一方写入终态 —— 前端因此永远显示"Agent 正在运行"。
// 本轮真实事故（TOOL_SCHEMA 制品缺失导致每次领取都失败）就是这样卡了 50 分钟。
//
// 只处理**被领取过**的运行（lease_expires_at 非空）。从未领取的运行交给
// SweepUnclaimedPiAgentRuns，用不同阈值与不同原因，避免把"没有 worker"误报成"worker 失联"。
//
// 系统级动作：不要求租约归属，但只处理租约已过期远超一个周期的运行，避免与活跃
// worker 竞争。已终态的运行会被忽略（幂等）。
func (s *Service) SweepStalledPiAgentRuns() (int, error) {
	cutoff := time.Now().UTC().Add(-piStalledLeasePeriods * piAgentLeaseDuration)
	runs, err := s.repo.StalledPiAgentRuns(cutoff, 50)
	if err != nil {
		return 0, err
	}
	return s.sweepPiRuns(runs, "pi_worker_stalled",
		"Pi worker 长时间未推进本轮（租约过期且无进展），已停止；请检查 agent 服务日志后重试")
}

// SweepUnclaimedPiAgentRuns 终结"长时间没有任何 worker 领取"的 Pi 运行。
//
// 与 SweepStalledPiAgentRuns 的区别只有两点：阈值更长、失败原因不同。原因必须不同，
// 否则运维无法区分"agent 服务没起来"与"agent 服务跑挂了"。
func (s *Service) SweepUnclaimedPiAgentRuns() (int, error) {
	cutoff := time.Now().Add(-piUnclaimedRunTimeout)
	runs, err := s.repo.UnclaimedPiAgentRuns(cutoff, 50)
	if err != nil {
		return 0, err
	}
	return s.sweepPiRuns(runs, "pi_worker_unavailable",
		"本轮长时间没有 Pi worker 领取，已停止；请确认 agent 服务已启动且 CANVAS_AGENT_INTERNAL_TOKEN 与后端一致，然后重试")
}

// sweepPiRuns 是两种清扫共用的终结逻辑。
//
// 必须同时置 CleanupPending：finishCloudAgentCleanup 的入口条件是
// `CleanupPending && 终态`。此前只写 failed，于是被判停的运行既不取消在跑的子任务、
// 也不回写已完成的媒体结果 —— 那部分工作会永久丢失。
func (s *Service) sweepPiRuns(runs []model.CloudAgentExecution, reason, message string) (int, error) {
	swept := 0
	for index := range runs {
		run := runs[index]
		if cloudAgentRunTerminal(run.Status) {
			continue
		}
		if err := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			state, decodeErr := cloudAgentDecode(current)
			if decodeErr != nil {
				return decodeErr
			}
			current.Status = "failed"
			current.FailureMessage = message
			current.CleanupPending = true
			state.event(run.ID, "run_failed", map[string]any{"text": message, "reason": reason})
			return cloudAgentSave(current, &state)
		}); err != nil {
			if errors.Is(err, repository.ErrCreationConflict) {
				continue // 有并发推进，交给它
			}
			return swept, err
		}
		swept++
	}
	return swept, nil
}

// PiFailRun accepts fatal startup failures only from the lease holder.
// Terminal callbacks remain idempotent after the session lease is released.
func (s *Service) PiFailRun(userID, runID, owner, reason string) error {
	run, err := s.piAgentLeaseRow(userID, runID, owner, false)
	if err != nil {
		var terminal bool
		run, terminal = s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return err
		}
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil
	}
	message := kernel.TruncateRunes(strings.TrimSpace(reason), 300)
	if message == "" {
		message = "Pi worker 无法继续本轮（未提供原因）"
	}
	err = s.mutatePiControl(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "failed"
		current.FailureMessage = message
		current.CleanupPending = true
		return appendWorkerEvent(current, "run_failed", map[string]any{
			"text": "Agent 运行无法继续：" + message, "reason": "pi_worker_fatal",
		})
	})
	if err != nil {
		return err
	}
	// Close collecting batches because a failed source cannot register finish_run.
	if detachErr := s.repo.DetachAgentGenerationBatchBySourceRun(userID, runID); detachErr != nil {
		log.Printf("[cloud-agent] detach generation batch for failed run %s: %v", runID, detachErr)
	}
	return nil
}
