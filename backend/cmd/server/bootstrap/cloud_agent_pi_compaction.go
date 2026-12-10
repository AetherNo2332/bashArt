package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agentcontext"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
)

const cloudAgentPiCompactionProtocol = "canvas-pi-compaction/v1"

type PiContextCompactionStart = pi.CompactionStart

type PiContextCompactionView = pi.CompactionView

type piCompactionEntry = pi.CompactionCommitEntry

type piCompactionDetails = pi.CompactionDetails

func (s *Host) PiBeginContextCompaction(userID, runID, owner string, input PiContextCompactionStart) (*PiContextCompactionView, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	if err := pi.ValidateCompactionStart(input); err != nil {
		return nil, err
	}
	session, entries, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return nil, err
	}
	start, err := s.piStartCompactionSource(run, entries, input)
	if err != nil {
		return nil, err
	}
	state, budget, source, native, nativeFallback := start.state, start.budget, start.source, start.native, start.nativeFallback
	operationID := cloudAgentPiCompactionOperationID(session.ID, runID, input, source.SourceDigest)
	existing, found := cloudAgentPiCompactionEntryForOperation(entries, operationID)
	facts := pi.CompactionStartFacts{RunID: runID, OperationID: operationID, Session: piCompactionSession(session), Count: state.ContextCompactionCount, Limit: cloudAgentMaxCompactionsPerRun, HasActive: state.ContextCompaction != nil}
	if found {
		facts.Existing = &existing
	}
	if state.ContextCompaction != nil {
		facts.ActiveOperation = state.ContextCompaction.PiOperationID
	}
	return pi.BeginCompaction(input, facts, pi.CompactionStartPorts{
		Prepare: func() error {
			for _, message := range source.Messages {
				if cloudAgentIsDeliveredInterjection(message, &state) {
					message[cloudAgentContextSourceKey] = "user_interjection"
				}
			}
			state.Canonical.Messages = source.Messages
			state.ContextCompaction = &cloudAgentContextCompaction{
				Status: "requested", SourceBytes: source.SourceBytes, TurnCount: source.CompactedTurnCount, Resume: true,
				PiOperationID: operationID, PiSourceDigest: source.SourceDigest,
				PiSessionRevision: session.Revision, PiSourceLeafID: session.ActiveLeafID,
				PiFirstKeptEntryID: source.FirstKeptEntryID, PiFirstKeptIndex: source.FirstKeptIndex,
				PiReason: input.Reason, PiWillRetry: input.WillRetry, PiTokensBefore: input.TokensBefore,
				PiNative: native,
			}
			if native == nil {
				checkpoint := cloudAgentFallbackCheckpoint(&state)
				checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
				state.ContextCompaction.PiFallbackCheckpoint = &checkpoint
				state.ContextCompaction.PiFallbackReason = "Pi 未提供有效原生压缩边界，已使用服务端裁切检查点"
			}
			state.event(runID, "context_compaction_requested", piStartCompactionRequestedPayload(input, source, operationID, native, nativeFallback))
			if native != nil {
				native.MaxTokens = budget.SummaryOutputTokens
			}

			return nil
		},
		Save: func() error {
			return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
				return cloudAgentSave(current, &state)
			})
		},
		View: func() (*pi.CompactionView, error) { return s.PiContextCompaction(userID, runID, owner, operationID) },
	})
}

// piStartCompaction holds what PiBeginContextCompaction derives from the active
// branch before it checks the session and records the request.
type piStartCompaction struct {
	state          cloudAgentRuntime
	budget         cloudAgentContextBudget
	source         cloudAgentPiCompactionSource
	native         *cloudAgentPiNativeCompaction
	nativeFallback string
}

// piStartCompactionSource projects the active branch into the compaction source
// and validates Pi's optional native preparation against it.
func (s *Host) piStartCompactionSource(run *model.CloudAgentExecution, entries []model.CloudAgentPiEntry, input PiContextCompactionStart) (piStartCompaction, error) {
	var start piStartCompaction
	branch, err := cloudAgentPiActiveBranch(entries, input.ActiveLeafID)
	if err != nil {
		return start, kernel.BadAuthRequest("Pi 压缩活动分支无效")
	}
	start.state, err = cloudAgentDecode(run)
	if err != nil {
		return start, err
	}
	start.budget = s.cloudAgentContextBudgetForRequest(start.state.Request)
	start.source, err = cloudAgentPiCompactionSourceForBranch(branch, input.ActiveLeafID, start.budget.KeepRecentTokens)
	if err != nil {
		return start, kernel.BadAuthRequest("Pi 压缩上下文无效")
	}
	start.native, start.nativeFallback, err = piNativeCompactionForStart(input, &start.source, branch)
	return start, err
}

// piStartCompactionGate checks the source session is unchanged and that no
// other compaction runs. inProgress=true means this operation already started.
func piStartCompactionGate(session *model.CloudAgentPiSession, state *cloudAgentRuntime, runID, operationID string, input PiContextCompactionStart) (bool, error) {
	active := ""
	if state.ContextCompaction != nil {
		active = state.ContextCompaction.PiOperationID
	}
	return pi.CompactionStartGate(piCompactionSession(session), runID, operationID, active, state.ContextCompaction != nil, state.ContextCompactionCount, cloudAgentMaxCompactionsPerRun, input)
}
func piCompactionSession(session *model.CloudAgentPiSession) pi.CompactionSession {
	return pi.CompactionSession{ID: session.ID, ActiveRunID: session.ActiveRunID, ActiveLeafID: session.ActiveLeafID, Revision: session.Revision}
}
func piCompactionBoundary(c *cloudAgentContextCompaction) *pi.CompactionBoundary {
	if c == nil {
		return nil
	}
	return &pi.CompactionBoundary{OperationID: c.PiOperationID, SourceLeafID: c.PiSourceLeafID, FirstKeptEntryID: c.PiFirstKeptEntryID, SourceDigest: c.PiSourceDigest, SessionRevision: c.PiSessionRevision, TokensBefore: c.PiTokensBefore}
}

// piNativeCompactionForStart validates Pi's optional native preparation. An
// invalid preparation is advisory and falls back to deterministic Go cutting.
func piNativeCompactionForStart(input PiContextCompactionStart, source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry) (*cloudAgentPiNativeCompaction, string, error) {
	return pi.PrepareNativeStart(input.Preparation, func() (*pi.NativeCompaction, error) {
		return cloudAgentPrepareNativeCompaction(input.Preparation, input.TokensBefore, source, branch)
	})
}

func piStartCompactionRequestedPayload(input PiContextCompactionStart, source cloudAgentPiCompactionSource, operationID string, native *cloudAgentPiNativeCompaction, nativeFallback string) map[string]any {
	event := pi.CompactionRequested(input, operationID, source.SourceDigest, source.SourceBytes, source.CompactedTurnCount, len(source.Messages)-source.FirstKeptIndex, native != nil, nativeFallback)
	raw, _ := json.Marshal(event)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return payload
}

func (s *Host) PiContextCompaction(userID, runID, owner, operationID string) (*PiContextCompactionView, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return &PiContextCompactionView{OperationID: operationID, Status: run.Status}, nil
	}
	session, entries, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return nil, err
	}
	if entry, ok := cloudAgentPiCompactionEntryForOperation(entries, operationID); ok {
		return piCompactionViewFromEntry(entry, session.Revision), nil
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	compaction := state.ContextCompaction
	if compaction == nil || compaction.PiOperationID != operationID {
		return nil, kernel.NotFound("Pi 压缩操作不存在")
	}
	if compaction.PiNative != nil {
		return cloudAgentNativeCompactionView(compaction)
	}
	if compaction.PiFallbackCheckpoint != nil {
		return cloudAgentFallbackCompactionView(compaction)
	}
	return nil, kernel.NotFound("Pi 压缩检查点不存在")
}

func cloudAgentFallbackCompactionView(c *cloudAgentContextCompaction) (*PiContextCompactionView, error) {
	if c == nil || c.PiFallbackCheckpoint == nil {
		return nil, pi.ErrOwnerUnavailable
	}
	return pi.FallbackCompactionView(*piCompactionBoundary(c), *c.PiFallbackCheckpoint, c.PiFallbackReason)
}

func (s *Host) PiCommitContextCompaction(userID, runID, owner, operationID string, input PiContextCompactionCommit) (int64, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return 0, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return 0, kernel.Forbidden("Agent 运行已结束")
	}
	entry, details, err := validatePiCompactionCommitEntry(operationID, input)
	if err != nil {
		return 0, err
	}
	session, entries, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return 0, err
	}
	if existing, ok := cloudAgentPiCompactionEntryForOperation(entries, operationID); ok {
		return piCompactionCommitReplay(existing, entry, details, session.Revision)
	}
	var updatedRevision int64
	err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return piCommitCompactionInState(current, repo, piCompactionCommit{userID: userID, runID: runID, operationID: operationID, input: input, entry: entry, details: details, updatedRevision: &updatedRevision})
	})
	if err != nil {
		return 0, err
	}
	return updatedRevision, nil
}

// validatePiCompactionCommitEntry decodes the compaction entry Pi wants to
// append and checks its identity, digest and checkpoint contract.
func validatePiCompactionCommitEntry(operationID string, input PiContextCompactionCommit) (piCompactionEntry, piCompactionDetails, error) {
	return pi.ValidateCompactionCommitEntry(operationID, input)
}

// piCompactionCommitReplay accepts an identical retry of an already appended
// compaction entry and rejects a retry whose content differs.
func piCompactionCommitReplay(existing, entry piCompactionEntry, details piCompactionDetails, revision int64) (int64, error) {
	return pi.CompactionCommitReplay(existing, entry, details, revision)
}

// piCompactionCommit carries one compaction commit into its checkpoint
// transaction; updatedRevision receives the appended session revision.
type piCompactionCommit struct {
	userID, runID, operationID string
	input                      PiContextCompactionCommit
	entry                      piCompactionEntry
	details                    piCompactionDetails
	updatedRevision            *int64
}

// piCommitCompactionInState runs inside the checkpoint transaction: it checks
// the entry against the server source, appends it to the Pi session and
// applies the checkpoint to the run.
func piCommitCompactionInState(current *model.CloudAgentExecution, repo *repository.Repository, commit piCompactionCommit) error {
	state, err := cloudAgentDecode(current)
	if err != nil {
		return err
	}
	revision, err := pi.CommitCompaction(commit.runID, commit.operationID, piCompactionBoundary(state.ContextCompaction), commit.input, commit.entry, commit.details, pi.CompactionCommitPorts{
		Expected: func(entry pi.CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error) {
			return piCompactionCommitExpected(&state, entry)
		},
		Session: func() (pi.CompactionSession, error) {
			session, _, err := repo.CloudAgentPiSession(commit.userID, current.ConversationID)
			if err != nil {
				return pi.CompactionSession{}, err
			}
			return piCompactionSession(session), nil
		},
		Append: func(session pi.CompactionSession, entry pi.CompactionCommitEntry) (int64, error) {
			row := model.CloudAgentPiEntry{SessionID: session.ID, EntryID: entry.ID, ParentID: *entry.ParentID, UserID: commit.userID, RunID: commit.runID, EntryJSON: string(commit.input.Entry)}
			return repo.AppendCloudAgentPiSessionEntries(commit.userID, current.ConversationID, commit.runID, commit.input.SessionRevision, entry.ID, []model.CloudAgentPiEntry{row})
		},
		Apply: func(checkpoint agentcontext.Checkpoint, mode, reason string) error {
			return applyCloudAgentContextCheckpoint(commit.runID, current, &state, checkpoint, mode, reason, false)
		},
	})
	if err != nil {
		return err
	}
	*commit.updatedRevision = revision
	return nil
}

// piCompactionCommitExpected returns the completed native result or the
// deterministic server fallback checkpoint.
func piCompactionCommitExpected(state *cloudAgentRuntime, entry piCompactionEntry) (agentcontext.Checkpoint, string, string, error) {
	c := state.ContextCompaction
	if c == nil {
		return agentcontext.Checkpoint{}, "", "", pi.ErrOwnerUnavailable
	}
	return pi.ExpectedCompactionCheckpoint(c.PiNative, c.PiFallbackCheckpoint, c.PiFallbackReason, entry)
}

type PiContextCompactionCommit = pi.CompactionCommitRequest

func cloudAgentPiCompactionOperationID(sessionID, runID string, input PiContextCompactionStart, sourceDigest string) string {
	return pi.CompactionOperationID(sessionID, runID, input, sourceDigest)
}

func cloudAgentPiCompactionEntryForOperation(entries []model.CloudAgentPiEntry, operationID string) (piCompactionEntry, bool) {
	raw := make([]json.RawMessage, 0, len(entries))
	for _, entry := range entries {
		raw = append(raw, json.RawMessage(entry.EntryJSON))
	}
	return pi.FindCompactionEntry(raw, operationID)
}

func piCompactionViewFromEntry(entry piCompactionEntry, revision int64) *PiContextCompactionView {
	return pi.CompactionViewFromEntry(entry, revision)
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

type shortplayAgentAsset = shortplay.AgentAsset

func cloudAgentListShortplayAssets(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if state == nil || strings.TrimSpace(state.Request.CanvasID) == "" {
		return nil, kernel.BadAuthRequest("短剧资产工具需要当前画布")
	}
	port, err := agentBusinessRead(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	raw, err := port.ListShortplayAssets(userID, state.Request.CanvasID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	var fields struct {
		Assets []shortplay.AgentAsset `json:"assets"`
	}
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	result["assets"] = fields.Assets
	return result, nil
}
func (s *Host) applyCloudAgentShortplayAsset(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, _ ...*shortplay.Service) (any, error) {
	port, err := agentBusinessRead(s, repo)
	if err != nil {
		return nil, err
	}
	raw, err := port.ApplyShortplayAsset(userID, canvasID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	value, err := canvasRuleResult(raw, nil)
	if err != nil {
		return nil, err
	}
	var wire struct {
		AssetID *int `json:"assetId"`
	}
	if err = json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	if wire.AssetID != nil {
		result, ok := value.(map[string]any)
		if !ok || result == nil {
			return nil, runops.ErrUnavailable
		}
		result["assetId"] = *wire.AssetID
	}
	return value, nil
}
func (s *Host) cloudAgentShortplayCanvas(userID string, canvas *model.CanvasProject) bool {
	if s == nil || s.ShortplayService == nil {
		return false
	}
	return s.ShortplayService.CanvasIsShortplay(userID, canvas)
}
func shortplayDomainFromServices(services ...*Host) *shortplay.Service {
	if len(services) == 0 || services[0] == nil {
		return nil
	}
	return services[0].ShortplayService
}
