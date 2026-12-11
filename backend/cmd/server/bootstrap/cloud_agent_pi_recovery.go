package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log"
	"strings"
	"time"
	"unicode/utf8"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/runlife"
	runliestore "yingce/backend/internal/agent/runlife/store"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/agent/sessiontools"
	agentworker "yingce/backend/internal/agent/worker"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

const piAgentLeaseDuration = pi.LeaseDuration

func (s *Host) ClaimPiAgent(owner string) (*PiAgentSnapshot, error) {
	return s.claimPiAgent(owner, "")
}
func (s *Host) ClaimPiAgentForWorker(owner, userScope string) (*PiAgentSnapshot, error) {
	return s.claimPiAgent(owner, userScope)
}
func (s *Host) claimPiAgent(owner, userScope string) (*PiAgentSnapshot, error) {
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
		return nil, runlife.StopRetiredRun(s.retiredSubagentStore(), run)
	}
	protected, err := s.repo.WorkerRecoveryProtectedWait(*run)
	if err != nil {
		return nil, err
	}
	if pi.RecoveryTakeoverExhausted(*run, protected, time.Now()) {
		err = runliestore.ControlMutator{Repo: s.repo, Codec: cloudAgentControlCodec{}}.MutateControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution) error {
			return failWorkerRecovery(current, "pi_worker_recovery_exhausted", "Pi worker 连续接管仍无进展，本轮已停止，请重试")
		})
		return nil, err
	}
	return s.piAgentSnapshot(run)
}

type piLeaseHost struct{ service *Host }

func (h piLeaseHost) Read(userID, runID string, hydrate bool) (*model.CloudAgentExecution, error) {
	if hydrate {
		return h.service.repo.CloudAgent(userID, runID)
	}
	return h.service.repo.CloudAgentControlRow(userID, runID)
}
func (h piLeaseHost) Missing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
func (h piLeaseHost) CheckRetired(run *model.CloudAgentExecution) error {
	if err := retiredSubagentExecutionError(run); err != nil {
		if stopErr := runlife.StopRetiredRun(h.service.retiredSubagentStore(), run); stopErr != nil {
			return stopErr
		}
		return err
	}
	return nil
}
func (h piLeaseHost) Lease(userID, id string) (*model.CloudAgentPiSession, error) {
	return h.service.repo.CloudAgentPiLease(userID, id)
}
func (h piLeaseHost) Session(userID, id string) (*model.CloudAgentPiSession, error) {
	session, _, err := h.service.repo.CloudAgentPiSession(userID, id)
	return session, err
}
func (h piLeaseHost) Renew(userID, runID, worker string, epoch int64, expiry time.Time) (bool, error) {
	return h.service.repo.RenewPiAgentLease(userID, runID, worker, epoch, expiry)
}
func (s *Host) RenewPiAgentLease(userID, runID, owner string) error {
	return pi.RenewRunLease(piLeaseHost{s}, userID, runID, owner)
}
func (s *Host) piAgentLeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, error) {
	return s.piAgentLeaseRow(userID, runID, owner, true)
}
func (s *Host) piAgentLeaseRow(userID, runID, owner string, hydrate bool) (*model.CloudAgentExecution, error) {
	return pi.LeasedRun(piLeaseHost{s}, userID, runID, owner, hydrate)
}

func (s *Host) piTerminalRunAfterLeaseFailure(userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	return pi.TerminalRunAfterLeaseFailure(piLeaseHost{s}, userID, runID, owner)
}

func (s *Host) PiAgentSnapshot(userID, runID, owner string) (*PiAgentSnapshot, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		var terminal bool
		run, terminal = s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return nil, err
		}
	}
	return s.piAgentSnapshot(run)
}
func (s *Host) repairLegacyGenerationWait(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if run == nil || run.WaitKind != cloudAgentLegacyGenerationsWaitKind {
		return run, nil
	}
	var repaired *model.CloudAgentExecution
	err := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := cloudAgentDecode(current)
		if err != nil {
			return err
		}
		current.RuntimePhase, current.WaitKind, current.WaitID, current.WaitReason = "running", "", "", ""
		if state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && state.Calls[state.CallIndex].Function.Name == "wait_generations" {
			call := state.Calls[state.CallIndex]
			cloudAgentToolResult(current.ID, &state, call, map[string]any{
				"removed": true, "pending": len(state.PendingGenerations), "results": []any{},
				"next": "wait_generations 已移除；生成任务仍在后台执行并回写画布。请根据当前事实调用 finish_run 结束本轮；如需生成完成后再继续，请在 finish_run.continuation 中声明 all_generations_terminal。",
			}, nil)
			state.PiToolBatchTaskID = ""
		}
		if err := cloudAgentSave(current, &state); err != nil {
			return err
		}
		repaired = current
		return nil
	})
	if errors.Is(err, repository.ErrCreationConflict) {
		return s.repo.CloudAgent(run.UserID, run.ID)
	}
	return repaired, err
}

func (s *Host) piAgentSnapshot(run *model.CloudAgentExecution) (*PiAgentSnapshot, error) {
	repaired, err := s.repairLegacyGenerationWait(run)
	if err != nil {
		return nil, err
	}
	if repaired != nil {
		run = repaired
	}
	if run, err := s.settleCloudAgentGenerationsAndReload(run); err != nil {
		return nil, err
	} else if run != nil {
		return s.piAgentSnapshotSettled(run)
	}
	return s.piAgentSnapshotSettled(run)
}
func (s *Host) piSnapshotState(run *model.CloudAgentExecution) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
	run, err := s.cloudAgentRefreshToolLoadout(run)
	if err != nil {
		return nil, cloudAgentRuntime{}, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, state, err
	}
	if !cloudAgentRunTerminal(run.Status) {
		if err := s.authorizeRegisteredAgentRun(run, &state); err != nil {
			var denied *kernel.AppError
			if errors.As(err, &denied) && denied.Reason == "agent_capability_directory_unavailable" {
				return nil, state, s.stopIncompatibleAgentDirectory(run, &state, err)
			}
			return nil, state, err
		}
	}
	return run, state, nil
}
func cloudAgentParentGenerationAllowance(state *cloudAgentRuntime) int {
	return pi.GenerationAllowance(state.Request.Budget.MaxGenerationTasks, state.Generations)
}

func (s *Host) LoadAgentContextSnapshot(scope AgentContextScope, policy AgentContextPolicy) (AgentContextSnapshot, error) {
	return agentcontext.LoadContext(scope, policy, s.AgentSharedPreferences, func(input agentcontext.ContextScope) (agentcontext.MemorySnapshot, error) {
		snapshot, err := s.agentScopeMemorySnapshot(input)
		return agentcontext.MemorySnapshot(snapshot), err
	})
}
func agentSharedPreferencesPrompt(prefs AgentSharedPreferences) string {
	return agentprofiles.SharedPreferencesPrompt(agentprofiles.SharedPreferences{
		Language: prefs.Language, Tone: prefs.Tone, Verbosity: prefs.Verbosity, Format: prefs.Format,
	})
}

func piRunContextMessages(state *cloudAgentRuntime) []PiRunContextMessage {
	canonical := state.Canonical
	if state.RunContext != nil {
		canonical = assembleCloudAgentRunContext(canonical, cloudAgentRunContextContents(state))
	}
	raw, err := json.Marshal(canonical.Messages)
	if err != nil {
		return nil
	}
	messages, err := pi.RunContextMessages(raw, cloudAgentContextSourceKey)
	if err != nil {
		return nil
	}
	return messages
}

const piStalledLeasePeriods = 6
const piUnclaimedRunTimeout = 30 * time.Minute

func (s *Host) SweepStalledPiAgentRuns() (int, error) {
	cutoff := time.Now().UTC().Add(-piStalledLeasePeriods * piAgentLeaseDuration)
	runs, err := s.repo.StalledPiAgentRuns(cutoff, 50)
	if err != nil {
		return 0, err
	}
	return s.sweepPiRuns(runs, "pi_worker_stalled",
		"Pi worker 长时间未推进本轮（租约过期且无进展），已停止；请检查 agent 服务日志后重试")
}
func (s *Host) SweepUnclaimedPiAgentRuns() (int, error) {
	cutoff := time.Now().Add(-piUnclaimedRunTimeout)
	runs, err := s.repo.UnclaimedPiAgentRuns(cutoff, 50)
	if err != nil {
		return 0, err
	}
	return s.sweepPiRuns(runs, "pi_worker_unavailable",
		"本轮长时间没有 Pi worker 领取，已停止；请确认 agent 服务已启动且 CANVAS_AGENT_INTERNAL_TOKEN 与后端一致，然后重试")
}

type piStalledSweepHost struct{ service *Host }

func (h piStalledSweepHost) Mutate(run model.CloudAgentExecution, apply func(*model.CloudAgentExecution) error) error {
	return h.service.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error { return apply(current) })
}
func (h piStalledSweepHost) Fail(current *model.CloudAgentExecution, reason, message string) error {
	state, err := cloudAgentDecode(current)
	if err != nil {
		return err
	}
	current.Status = "failed"
	current.FailureMessage = message
	current.CleanupPending = true
	state.event(current.ID, "run_failed", map[string]any{"text": message, "reason": reason})
	return cloudAgentSave(current, &state)
}
func (h piStalledSweepHost) Conflict(err error) bool {
	return errors.Is(err, repository.ErrCreationConflict)
}
func (s *Host) sweepPiRuns(runs []model.CloudAgentExecution, reason, message string) (int, error) {
	return pi.SweepStalled(piStalledSweepHost{s}, runs, reason, message)
}
func (s *Host) PiFailRun(userID, runID, owner, reason string) error {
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
	err = runliestore.ControlMutator{Repo: s.repo, Codec: cloudAgentControlCodec{}}.MutateControl(userID, runID, run.Revision, func(current *model.CloudAgentExecution) error {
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
	if detachErr := s.repo.DetachAgentGenerationBatchBySourceRun(userID, runID); detachErr != nil {
		log.Printf("[cloud-agent] detach generation batch for failed run %s: %v", runID, detachErr)
	}
	return nil
}

var generationContinuationInstructionLimit = message.InstructionLimit
var cloudAgentGenerationContinuationPrompt = message.ContinuationPrompt

func (s *Host) generationContinuationRequest(batch model.AgentGenerationBatch) (CloudAgentRequest, error) {
	return s.AgentMessageRuntime.ContinuationRequest(batch)
}
func (s *Host) detachTerminatedGenerationBatch(tx cloudAgentToolStore, userID, runID string) error {
	if tx == nil {
		return nil
	}
	return tx.DetachAgentGenerationBatchBySourceRun(userID, runID)
}
func runeCount(value string) int {
	return utf8.RuneCountInString(value)
}

type AgentConversationMessageRequest = message.AgentConversationMessageRequest
type AgentMessageReceipt = message.AgentMessageReceipt
type AgentMessageQueueView = message.AgentMessageQueueView
type AgentQueuedMessageUpdate = message.AgentQueuedMessageUpdate
type AgentMessageQueueUpdate = message.AgentMessageQueueUpdate
type AgentUISetting = model.AgentUISetting
type agentMessageStoredRequest = message.StoredRequest

func (s *Host) sendAgentConversationMessage(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	return s.AgentMessageRuntime.Send(userID, conversationID, input)
}
func (s *Host) agentMessageReceipt(userID, conversationID, id string) (*AgentMessageReceipt, error) {
	return s.AgentMessageRuntime.Receipt(userID, conversationID, id)
}
func (s *Host) requireAgentQueueOwner(userID, conversationID string) error {
	return s.AgentMessageRuntime.RequireOwner(userID, conversationID)
}
func (s *Host) PrepareAgentMessageRun(ctx context.Context, userID string, request CloudAgentRequest, parentID, origin string) (message.Admission, error) {
	var admission repository.CloudAgentAdmission
	_, err := s.createCloudAgentRunScoped(ctx, userID, request, parentID, &cloudAgentRunScope{Prepared: &admission, SkillMountParentID: origin})
	return message.Admission{Execution: admission.Execution, Task: admission.Task, Order: admission.Order, Skills: admission.Skills}, err
}
func (s *Host) FrozenAgentMessageRequest(run *model.CloudAgentExecution) (CloudAgentRequest, error) {
	state, err := cloudAgentDecode(run)
	return state.Request, err
}
func (s *Host) AuthorizeAgentMessage(userID string, request CloudAgentRequest) (string, error) {
	definition, err := s.ResolveAgentDefinition(agentBusinessScope(request).Type, request.AgentDefinitionID)
	if err != nil {
		return "", err
	}
	_, err = s.authorizeAgentDefinition(definition, userID, request)
	return definition.ID, err
}
func (s *Host) ValidateAgentMessageRequest(request *CloudAgentRequest, inherited bool) error {
	if !inherited {
		return validateCloudAgentRequest(request)
	}
	for _, validate := range []func(*CloudAgentRequest) error{validateAgentBusinessScope, validateCloudAgentRequestBasics, validateCloudAgentRequestFocus} {
		if err := validate(request); err != nil {
			return err
		}
	}
	return nil
}
func (s *Host) AgentOperationLeaseRow(userID, runID, owner string, strict bool) (*model.CloudAgentExecution, error) {
	return s.piAgentLeaseRow(userID, runID, owner, strict)
}
func (s *Host) AgentOperationLeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, error) {
	return s.piAgentLeasedRun(userID, runID, owner)
}
func (s *Host) AgentOperationTerminal(userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	return s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
}

type AgentRunGrant = agentworker.AgentRunGrant

func (s *Host) cloudAgentPrincipal(repo *repository.Repository, run *model.CloudAgentExecution, caps ...identity.Capability) (identity.Principal, error) {
	if s == nil || repo == nil || s.AgentPrincipalStoreForStore == nil {
		return identity.Principal{}, sessionprincipal.ErrUnavailable
	}
	port, err := s.AgentPrincipalStoreForStore(repo)
	if err != nil {
		return identity.Principal{}, err
	}
	return sessionprincipal.ForRun(port, run, caps...)
}
func (s *Host) cloudAgentRunPrincipal(repo *repository.Repository, state *cloudAgentRuntime, userID string, caps ...identity.Capability) (identity.Principal, error) {
	if s == nil || repo == nil || state == nil || s.AgentPrincipalStoreForStore == nil {
		return identity.Principal{}, sessionprincipal.ErrUnavailable
	}
	port, err := s.AgentPrincipalStoreForStore(repo)
	if err != nil {
		return identity.Principal{}, err
	}
	return sessionprincipal.ForState(port, userID, state.RuntimeRunID, caps...)
}
func (s *Host) cloudAgentCanvasCommandService(repo *repository.Repository) (*commands.Service, error) {
	if s == nil || repo == nil || s.AgentCanvasCommandsForStore == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	return s.AgentCanvasCommandsForStore(repo)
}

type cloudAgentToolOutsideReads struct {
	inspectionResult any
	inspectionErr    error
	skillResult      any
	skillErr         error
}

// cloudAgentToolStore is the narrow persistence capability a tool checkpoint
// needs. Keeping it GORM-free prevents the checkpoint from becoming a
// composition-boundary carrier.
type cloudAgentToolStore interface {
	AgentGenerationBatchBySourceRun(userID, sourceRunID string) (*model.AgentGenerationBatch, error)
	ArmAgentGenerationBatch(userID, batchID, when, instruction, requestJSON string) (*model.AgentGenerationBatch, error)
	DetachAgentGenerationBatch(userID, batchID string) error
	DetachAgentGenerationBatchBySourceRun(userID, sourceRunID string) error
}

type cloudAgentToolCheckpoint struct {
	run                *model.CloudAgentExecution
	state              *cloudAgentRuntime
	call               cloudAgentCall
	allowed            bool
	policy             platform.RuntimePolicySetting
	outside            cloudAgentToolOutsideReads
	repo               cloudAgentToolStore
	finishContinuation *cloudAgentFinishRunContinuation
	finishBatch        *model.AgentGenerationBatch
}

func (s *Host) checkpointCloudAgentToolCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return s.terminateCloudAgent(run, "Agent 运行策略不可用，本轮已停止")
	}
	state.CallLimits = cloudAgentCallLimitsForPolicy(policy.Task)
	outside, budgetExhausted := s.readCloudAgentToolOutsideCheckpoint(run, state, call, allowed)
	if budgetExhausted {
		return s.failCloudAgent(run, state, cloudAgentImageInspectionBudgetMessage)
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	tc := &cloudAgentToolCheckpoint{run: run, state: state, call: call, allowed: allowed, policy: policy, outside: outside, repo: s.repo}
	checkpoint := func(dbRepo *repository.Repository) error {
		tc.repo = dbRepo
		return dbRepo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
			tc.repo = repo
			outcome := s.runCloudAgentCheckpointTool(tc, current, repo)
			if outcome.finished {
				return outcome.err
			}
			return s.settleCloudAgentToolResult(tc, current, outcome)
		})
	}
	return checkpoint(s.repo)
}
func (s *Host) readCloudAgentToolOutsideCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) (reads cloudAgentToolOutsideReads, budgetExhausted bool) {
	if allowed && call.Function.Name == "canvas_inspect_image" && state.Request.VisionEnabled {
		reads.inspectionResult, reads.inspectionErr = s.prepareCloudAgentImageInspection(run.UserID, state.Request.CanvasID, state, call)
		if errors.Is(reads.inspectionErr, errCloudAgentImageInspectionBudget) {
			return reads, true
		}
	}
	if allowed && sessiontools.OutsideRead(call.Function.Name) {
		reads.skillResult, reads.skillErr = cloudAgentReadToolCached(s.repo, run.UserID, state, call, s)
	}
	if allowed && call.Function.Name == "memory_update" {
		reads.skillResult, reads.skillErr = s.cloudAgentHandleMemoryUpdate(s.repo, run.UserID, run.ID, state, call)
	}
	return reads, false
}
func (s *Host) runCloudAgentCheckpointTool(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, repo *repository.Repository) cloudAgentToolOutcome {
	outcome, err := sessiontools.CheckpointTool(tc.call.Function.Name, tc.allowed, sessiontools.CheckpointPorts[cloudAgentToolOutcome]{
		NativeRead: func() cloudAgentToolOutcome {
			return cloudAgentToolOutcome{toolErr: cloudAgentSkillReadChannelRejection()}
		},
		Unadvertised: func() cloudAgentToolOutcome {
			_, message := cloudAgentUnadvertisedToolAdmission(tc.state, tc.call.Function.Name)
			return cloudAgentToolOutcome{toolErr: kernel.BadAuthRequest(message)}
		},
		Business: func() (cloudAgentToolOutcome, bool) {
			run, state, policy := tc.run, tc.state, tc.policy
			var nodeHosts runops.NodeHostsSource
			if s != nil && s.AgentCanvasNodeHosts != nil {
				nodeHosts = func() (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
					return s.AgentCanvasNodeHosts(repo, run.UserID)
				}
			}
			models := runops.NodeModelsFrom(nodeHosts)
			port := canvasWriteBinding{canvasWriteReads: canvasWriteReads{
				board: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentBuildBoard(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
				},
				ops: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentCanvasWithContext(repo, run.UserID, state.Request.CanvasID, c, policy, &cloudAgentCanvasWriteContext{Ledger: state.CanvasRead, RequireRead: true, Models: models}, cloudAgentCanvasEventRecorder(run.ID, state)))
				},
				bind: func(c cloudAgentCall, bound bool) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentAssetBinding(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state), bound))
				},
				history: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentHistory(repo, run.UserID, state.Request.CanvasID, run.ID, state, c, policy))
				},
				director: func(c cloudAgentCall) (runops.DirectorWriteResult, error) {
					plan, value, err := s.applyCloudAgentDirectorMutation(repo, run.UserID, state.Request.CanvasID, run.ID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state))
					raw, err := canvasWriteJSON(value, err)
					return runops.DirectorWriteResult{Result: raw, Plan: plan}, err
				},
			}, canvasWriteMutations: canvasWriteMutations{
				arrange: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentArrangeNodes(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
				},
				table: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(s.applyCloudAgentBatchTableMutation(repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
				},
				character: func(c cloudAgentCall) (json.RawMessage, error) {
					return canvasWriteJSON(applyCloudAgentCharacterCreate(s, repo, run.UserID, state.Request.CanvasID, c, policy, cloudAgentCanvasEventRecorder(run.ID, state)))
				},
				asset: func(c cloudAgentCall) (json.RawMessage, error) {
					port, err := agentBusinessRead(s, repo)
					if err != nil {
						return nil, err
					}
					return canvasWriteJSON(applyCloudAgentShortplayAsset(port, run.UserID, state.Request.CanvasID, c))
				},
				facade: func(c cloudAgentCall) (json.RawMessage, *canvasWritePlanState, error) {
					if s == nil {
						return nil, nil, errors.New("canvas service unavailable")
					}
					value, cursor, err := s.runCanvasCommandFacade(run, state, c, repo, policy)
					raw, err := canvasWriteJSON(value, err)
					return raw, cursor, err
				},
			}}

			return runCloudAgentCanvasWriteTool(tc, port)
		},
		Control: func() cloudAgentToolOutcome { return s.runCloudAgentControlTool(tc, current, repo) },
	})
	if err != nil {
		return cloudAgentToolFinished(err)
	}
	return outcome
}

var cloudAgentSkillReadChannelRejection = sessiontools.SkillReadChannelRejection

func (s *Host) runCloudAgentControlTool(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, repo *repository.Repository) cloudAgentToolOutcome {
	run, state, call := tc.run, tc.state, tc.call
	switch sessiontools.SelectControl(call.Function.Name) {
	case sessiontools.ControlCategory:
		state.SelectedToolCategory = call.Function.Name
		state.ActivatedToolCategories = cloudAgentAppendActivatedCategory(state.ActivatedToolCategories, call.Function.Name)
		return cloudAgentToolOutcome{result: map[string]any{"category": call.Function.Name, "tools": cloudAgentCategoryChildren(state.Canonical.Tools, call.Function.Name)}}
	case sessiontools.ControlInspection:
		return s.settleCloudAgentImageInspection(tc, repo)
	case sessiontools.ControlFinish:
		result, err := cloudAgentFinishRun(tc, current, call)
		return cloudAgentToolOutcome{result: result, toolErr: err}
	case sessiontools.ControlOutside:
		return cloudAgentToolOutcome{result: tc.outside.skillResult, toolErr: tc.outside.skillErr}
	}
	result, err := cloudAgentReadToolCached(repo, run.UserID, state, call, s)
	return cloudAgentToolOutcome{result: result, toolErr: err}
}
func (s *Host) settleCloudAgentImageInspection(tc *cloudAgentToolCheckpoint, repo *repository.Repository) cloudAgentToolOutcome {
	run, state := tc.run, tc.state
	result, toolErr := tc.outside.inspectionResult, tc.outside.inspectionErr
	inspection, ok := result.(cloudAgentImageInspection)
	err := sessiontools.SettleInspection(sessiontools.Inspection{Valid: ok, Present: result != nil, Error: toolErr, Summary: inspection.Summary != nil,
		Attached: strings.TrimSpace(inspection.ImageURL) != "", VisionTail: state.VisionRequestTail, CacheKey: inspection.CacheKey,
		NodeID: stringValue(inspection.Receipt["nodeId"]), Short: stringValue(inspection.Summary["short"]), Signature: stringValue(inspection.Receipt["contentSignature"])}, sessiontools.InspectionPorts{
		Persist: func() error {
			runtime, err := s.AgentMediaForStore(repo)
			if err != nil {
				return err
			}
			return s.persistCloudAgentVisionCache(runtime, run.UserID, state.Request.CanvasID, inspection)
		},
		Observe: func(text string, hasCalls bool) { state.cloudAgentRecordImageObservations(text, hasCalls) },
		Mark:    state.markCanvasImageInspection,
		Count: func(key string) {
			if state.ImageInspectionReads == nil {
				state.ImageInspectionReads = map[string]int{}
			}
			state.ImageInspectionReads[key]++
		},
	})
	return cloudAgentToolOutcome{result: result, toolErr: err}
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
const cloudAgentMaxReadToolCallsPerRun = platform.DefaultRuntimeAgentReadCallsPerRun

var cloudAgentReadToolCacheable = runops.ReadToolCacheable
var cloudAgentReadCall = runops.ReadCall
var cloudAgentReadToolReadOnly = runops.ReadToolReadOnly
var cloudAgentReadCacheKey = runops.ReadCacheKey
var cloudAgentReplayCachedError = runops.ReplayCachedError

func cloudAgentReadCacheKeyForState(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) string {
	if state == nil {
		return runops.ReadCacheKey(call)
	}
	svc := firstService(services...)
	if svc == nil || repo == nil || svc.AgentCanvasReadRevisionForStore == nil {
		return runops.ReadCacheKey(call)
	}
	reader, err := svc.AgentCanvasReadRevisionForStore(repo)
	if err != nil || nilReadPort(reader) {
		return runops.ReadCacheKey(call)
	}
	return runops.ReadCacheKeyForCanvas(reader, userID, state.Request.CanvasID, call)
}
func cloudAgentCacheView(state *cloudAgentRuntime) *runops.ReadCacheView {
	if state == nil {
		return nil
	}
	return &runops.ReadCacheView{ToolReadResults: state.ToolReadResults, ToolReadReplays: state.ToolReadReplays, ReadToolCalls: state.ReadToolCalls, Limit: state.callLimits().ReadCallsPerRun, InContext: func(raw json.RawMessage) bool { return cloudAgentReadResultInContext(state, raw) }}
}
func cloudAgentSyncCacheView(state *cloudAgentRuntime, view *runops.ReadCacheView) {
	if state == nil || view == nil {
		return
	}
	state.ToolReadResults, state.ToolReadReplays, state.ReadToolCalls = view.ToolReadResults, view.ToolReadReplays, view.ReadToolCalls
}

type cloudAgentCacheReadOperation struct {
	read func(bool) (json.RawMessage, error)
}

func (h cloudAgentCacheReadOperation) Read(cache bool) (json.RawMessage, error) { return h.read(cache) }
func cloudAgentReadToolCached(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	view := cloudAgentCacheView(state)
	defer func() { cloudAgentSyncCacheView(state, view) }()
	live := firstService(services...) != nil && (call.Function.Name == "canvas" || call.Function.Name == "canvas_get_state")
	key := cloudAgentReadCacheKeyForState(repo, userID, state, call, services...)
	var actual any
	called := false
	operation := cloudAgentCacheReadOperation{read: func(cache bool) (json.RawMessage, error) {
		called = true
		if state != nil && view != nil {
			state.ReadToolCalls = view.ReadToolCalls
			state.readCacheExecution = cache
			defer func() { state.readCacheExecution = false }()
		}
		result, err := cloudAgentReadTool(repo, userID, state, call, services...)
		actual = result
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}}
	raw, err := runops.ReadCached(view, call, key, live, operation)
	if called {
		return actual, err
	}
	if err != nil {
		return nil, err
	}
	var result any
	err = json.Unmarshal(raw, &result)
	return result, err
}
func cloudAgentReplayCachedRead(state *cloudAgentRuntime, key string, cached cloudAgentCachedToolResult) (any, bool, error) {
	view := cloudAgentCacheView(state)
	defer func() { cloudAgentSyncCacheView(state, view) }()
	return runops.ReplayCachedRead(view, key, cached)
}
func cloudAgentCacheReadOutcome(state *cloudAgentRuntime, key string, result any, err error) error {
	view := cloudAgentCacheView(state)
	defer func() { cloudAgentSyncCacheView(state, view) }()
	return runops.CacheReadOutcome(view, key, result, err)
}
