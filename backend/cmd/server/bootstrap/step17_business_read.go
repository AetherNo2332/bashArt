package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionprincipal"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	"yingce/backend/internal/skills"
	taskmod "yingce/backend/internal/task"
)

type step17BusinessRead struct {
	repo      *repository.Repository
	principal sessionprincipal.Store
	commands  *commands.Service
	shortplay *shortplay.Service
}

func newStep17BusinessRead(repo *repository.Repository, principals func(*repository.Repository) (sessionprincipal.Store, error), cmds func(*repository.Repository) (*commands.Service, error), domain *shortplay.Service) (runops.BusinessReadPort, error) {
	if repo == nil || principals == nil || cmds == nil || domain == nil {
		return nil, runops.ErrUnavailable
	}
	store, err := principals(repo)
	if err != nil {
		return nil, err
	}
	if step17MediaNil(store) {
		return nil, sessionprincipal.ErrUnavailable
	}
	cs, err := cmds(repo)
	if err != nil {
		return nil, err
	}
	if cs == nil {
		return nil, runops.ErrUnavailable
	}
	bound, err := domain.WithStore(shortplaypersist.Store{Repository: repo}, shortplaypersist.Canvas{Commands: cs, Repository: repo})
	if err != nil {
		return nil, err
	}
	if bound == nil {
		return nil, runops.ErrUnavailable
	}
	return &step17BusinessRead{repo: repo, principal: store, commands: cs, shortplay: bound}, nil
}
func (h *step17BusinessRead) ReadTask(req runops.ScopedTaskRead, scope func(*model.CloudAgentExecution) (runops.Scope, error)) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	var resolve func(string) (string, string, error)
	if scope != nil {
		resolve = func(id string) (string, string, error) {
			row, err := h.repo.CloudAgent(req.UserID, id)
			if err != nil {
				return "", "", err
			}
			if row == nil {
				return "", "", runops.ErrUnavailable
			}
			s, err := scope(row)
			return s.Type, s.ID, err
		}
	}
	return taskmod.ReadAgentDiagnostic(h, req.UserID, req.Call.Function.Arguments, taskmod.AgentReadScope{Type: req.ScopeType, ID: req.ScopeID, Isolated: req.Isolated}, resolve)
}
func (h *step17BusinessRead) ReadBatchTable(userID, canvasID, arguments string) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	var args struct {
		NodeID string `json:"nodeId"`
		Offset int    `json:"offset"`
	}
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return nil, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	if err := agentruntime.ValidateIdentifier(args.NodeID, "批量创作表节点ID", 80); err != nil || args.Offset < 0 {
		return nil, kernel.BadAuthRequest("批量创作表节点ID或分页参数无效")
	}
	row, _, doc, err := h.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	if row == nil || doc == nil {
		return nil, runops.ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err = canvasruntime.BatchTableNode(raw, args.NodeID); err != nil {
		return nil, err
	}
	view, err := (canvasruntime.ReadAdapter{Host: step17ReadProjection()}).State(h.repo, userID, canvasID, doc, 0, []string{args.NodeID}, args.Offset)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	return canvasruntime.BatchTableReadResult(body, args.NodeID)
}
func (h *step17BusinessRead) ReadAgentTask(userID, id string) (*model.Task, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	row, err := taskmod.New(h.repo).Query(context.Background(), userID, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, runops.ErrUnavailable
	}
	return row, nil
}
func (h *step17BusinessRead) ReadAgentDiagnostic(task *model.Task) (json.RawMessage, error) {
	if h == nil || h.repo == nil || task == nil {
		return nil, runops.ErrUnavailable
	}
	return json.Marshal(taskmod.Diagnostic(h.repo, task))
}
func (h *step17BusinessRead) AgentTaskCanvas(id string) (string, string, error) {
	if h == nil || h.repo == nil {
		return "", "", runops.ErrUnavailable
	}
	row, err := h.repo.CanvasTaskBinding(id)
	if err != nil {
		return "", "", err
	}
	if row == nil {
		return "", "", runops.ErrUnavailable
	}
	return row.OwnerID, row.CanvasID, nil
}
func (h *step17BusinessRead) ReadMediaVersions(userID, runID, canvasID string, args runops.CanvasStateReadArgs) (json.RawMessage, error) {
	if err := runops.ValidateMediaVersionRead(args); err != nil {
		return nil, err
	}
	if h == nil || h.repo == nil || step17MediaNil(h.principal) || h.commands == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	principal, err := sessionprincipal.ForState(h.principal, userID, runID, identity.CapabilityRead)
	if err != nil {
		return nil, err
	}
	page, err := h.commands.ReadMediaVersions(context.Background(), principal, canvasID, args.NodeIDs[0])
	if err != nil {
		return nil, kernel.WrapAppError(400, err.Error(), err)
	}
	return json.Marshal(struct {
		NodeID        string             `json:"nodeId"`
		MediaVersions mediaversions.Page `json:"mediaVersions"`
	}{args.NodeIDs[0], page})
}
func (h *step17BusinessRead) shortplayRead() (*shortplay.Service, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	return shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: h.repo}})
}
func (h *step17BusinessRead) ListShortplayAssets(userID, canvasID, arguments string) (json.RawMessage, error) {
	s, err := h.shortplayRead()
	if err != nil {
		return nil, err
	}
	return s.ListAgentAssetsRaw(userID, canvasID, arguments)
}
func (h *step17BusinessRead) PlanShortplayAsset(userID, canvasID, arguments string) (agentadapter.MutationPreview, error) {
	s, err := h.shortplayRead()
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	plan, err := s.PrepareAgentAsset(userID, canvasID, arguments)
	if err != nil {
		return agentadapter.MutationPreview{}, step17ShortplayError(err)
	}
	if plan == nil {
		return agentadapter.MutationPreview{}, runops.ErrUnavailable
	}
	raw, err := json.Marshal(plan.Preview)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	var preview agentadapter.MutationPreview
	err = json.Unmarshal(raw, &preview)
	return preview, err
}
func (h *step17BusinessRead) ApplyShortplayAsset(userID, canvasID, arguments string) (json.RawMessage, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() || h.shortplay == nil || h.commands == nil {
		return nil, runops.ErrUnavailable
	}
	s, err := h.shortplay.WithStore(shortplaypersist.Store{Repository: h.repo}, shortplaypersist.Canvas{Commands: h.commands, Repository: h.repo})
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, runops.ErrUnavailable
	}
	raw, err := s.ApplyAgentAssetRaw(userID, canvasID, arguments)
	return raw, step17ShortplayError(err)
}
func step17ShortplayError(err error) error {
	if err == nil {
		return nil
	}
	message, other := shortplay.AgentError(err)
	if message != "" {
		return canvasruntime.NewArgumentError(kernel.BadAuthRequest(message))
	}
	return other
}

func (s *Host) piAgentSnapshotSettled(run *model.CloudAgentExecution) (*PiAgentSnapshot, error) {
	run, state, err := s.piSnapshotState(run)
	if err != nil {
		return nil, err
	}
	budget := s.cloudAgentContextBudgetForRequest(state.Request)
	if limits, limitErr := s.cloudAgentStepLimits(); limitErr == nil {
		if output := cloudAgentStepOutputBudget(limits, state.BoostStepOutputBudget); output > 0 {
			budget.MaxOutputTokens = min(budget.MaxOutputTokens, output)
		}
	}
	tools, err := piSnapshotToolSpecs(&state)
	if err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(state.Canonical)
	if err != nil {
		return nil, err
	}
	session, sessionEntries, err := s.repo.CloudAgentPiSession(run.UserID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil {
		return nil, err
	}
	if session.AgentConversationBinding != run.AgentConversationBinding {
		return nil, kernel.Forbidden("Pi 会话与运行的业务归属不一致")
	}
	entryViews := make([]PiAgentSessionEntry, 0, len(sessionEntries))
	for _, entry := range sessionEntries {
		entryViews = append(entryViews, PiAgentSessionEntry{RunID: entry.RunID, Entry: json.RawMessage(entry.EntryJSON)})
	}
	historicalReceipts, err := s.piHistoricalFinishReceipts(run, entryViews)
	if err != nil {
		return nil, err
	}
	pendingCompaction := piSnapshotPendingCompaction(&state)
	mode := kernel.FirstNonEmpty(state.SkillRuntimeMode, cloudAgentSkillRuntimeLegacy)
	nativeSkills, err := s.piSnapshotNativeSkills(run, &state, mode)
	if err != nil {
		return nil, err
	}
	pendingInterjections := make([]PiPendingInterjection, 0, len(state.PendingInterjections))
	var visionBudget *pi.SnapshotVisionBudget
	if state.Request.VisionEnabled {
		budget, budgetErr := s.cloudAgentVisionBatchBudget(state.Request)
		if budgetErr == nil {
			visionBudget = &pi.SnapshotVisionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}
		}
	}
	for _, item := range state.PendingInterjections {
		pendingInterjections = append(pendingInterjections, PiPendingInterjection{ID: item.ID, Text: item.Text, Source: item.Source, CreatedAt: item.CreatedAt})
	}
	var pendingBatch *PiToolBatchRequest
	if state.PiToolBatchTaskID != "" && len(state.Calls) > 0 {
		pendingBatch = &PiToolBatchRequest{TaskID: state.PiToolBatchTaskID, Calls: piWorkerCalls(state.Calls)}
	}
	return &PiAgentSnapshot{
		RunID: run.ID, UserID: run.UserID, Revision: run.Revision, Status: run.Status,
		PiSessionID: session.ID, PiSessionRevision: session.Revision, PiSessionLeaseEpoch: session.LeaseEpoch, PiSessionHeader: json.RawMessage(session.HeaderJSON),
		PiSessionEntries: entryViews, HistoricalToolReceipts: historicalReceipts, PiActiveLeafID: session.ActiveLeafID,
		Request: state.Request, ModelLimits: budget, Canonical: canonical, RunContext: piRunContextMessages(&state), ActiveTask: state.ActiveTaskID, LastTaskID: state.LastStepTaskID, NoToolTaskID: state.PiNoToolTaskID, NoToolNudge: state.PiNoToolNudge, ModelFailureTaskID: state.PiModelFailureTaskID, ModelFailureNudge: state.PiModelFailureNudge, PendingInterjections: pendingInterjections, PendingContextCompaction: pendingCompaction, Tools: tools, ToolCatalog: cloudAgentToolNames(state.Canonical.Tools),
		CapabilityDirectory: piAgentCapabilityDirectory(&state),
		Opened:              state.ActivatedToolCategories, PiMessages: pi.Messages(run.Transcript),
		PendingToolBatch: pendingBatch,
		SkillRuntimeMode: mode, Skills: nativeSkills,
		VisionBatchBudget: visionBudget,
		VisionRequestTail: state.VisionRequestTail,
		Harness:           cloudAgentFrozenHarness(state.Snapshot),
	}, nil
}

type piSnapshotToolsHost struct{ state *cloudAgentRuntime }

func (h piSnapshotToolsHost) Allowed(name string) bool {
	return cloudAgentRunAllowsTool(h.state, name) && cloudAgentToolAdvertisedForRun(h.state, name)
}
func (h piSnapshotToolsHost) Category(name string) string { return cloudAgentToolCategory(name) }
func piSnapshotToolSpecs(state *cloudAgentRuntime) ([]PiAgentToolSpec, error) {
	raw, err := json.Marshal(state.Canonical.Tools)
	if err != nil {
		return nil, err
	}
	return pi.SnapshotToolSpecs(raw, piSnapshotToolsHost{state})
}
func piSnapshotPendingCompaction(state *cloudAgentRuntime) *PiPendingContextCompaction {
	compaction := state.ContextCompaction
	if compaction == nil || compaction.PiOperationID == "" {
		return nil
	}
	return &PiPendingContextCompaction{
		OperationID: compaction.PiOperationID, SessionRevision: compaction.PiSessionRevision,
		ActiveLeafID: compaction.PiSourceLeafID, Reason: compaction.PiReason,
		WillRetry: compaction.PiWillRetry, TokensBefore: compaction.PiTokensBefore,
	}
}
func (s *Host) piSnapshotNativeSkills(run *model.CloudAgentExecution, state *cloudAgentRuntime, mode string) ([]PiSkillSnapshot, error) {
	return pi.SnapshotNativeSkills(mode == cloudAgentSkillRuntimeNative, pi.SnapshotSkillRecoveryPorts{
		Read:      func() ([]PiSkillSnapshot, error) { return s.piNativeSkillSnapshots(run.UserID, state.Skills) },
		Permanent: skills.IsPermanentFrozenSkillError,
		Fail:      func(message string) error { return s.failCloudAgent(run, state, message) },
		Cleanup: func() error {
			terminal, err := s.repo.CloudAgent(run.UserID, run.ID)
			if err != nil {
				return err
			}
			return s.finishCloudAgentCleanup(context.Background(), terminal)
		},
	})
}

func cloudAgentCompactionReadingFor(budget cloudAgentContextBudget, projectedTokens int, state *cloudAgentRuntime) (cloudAgentPressureReading, bool) {
	var anchor *cloudAgentTokenAnchor
	if state != nil {
		anchor = state.TokenAnchor
	}
	return agentcontext.CompactionReading(budget, projectedTokens, anchor)
}
func (s *Host) cloudAgentRequestCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, budget cloudAgentContextBudget, projectedTokens int) (bool, error) {
	if run == nil || state == nil {
		return false, nil
	}
	projection, err := agentcontext.ProjectCompaction(agentcontext.CompactionFacts{
		Pending: state.ContextCompaction != nil, ActiveTaskID: state.ActiveTaskID,
		Count: state.ContextCompactionCount, Budget: budget, EstimatedTokens: projectedTokens, Anchor: state.TokenAnchor,
	}, mediaDecode[[]json.RawMessage](contextMetricJSON(state.Canonical.Messages), nil))
	if err != nil {
		return false, err
	}
	if !projection.Needed {
		return false, nil
	}
	request := projection.Request
	state.ContextCompaction = &cloudAgentContextCompaction{Status: request.Status, SourceBytes: request.SourceBytes, TurnCount: request.TurnCount, Resume: request.Resume, ProjectedTokens: request.ProjectedTokens, UsableInputTokens: request.UsableInputTokens, Ratio: request.Ratio, TokenSource: request.TokenSource}
	state.event(run.ID, projection.Event.Type, contextMetricResult(projection.Event.Payload, nil))
	return true, s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, state)
	})
}
func cloudAgentConversationTurnCount(messages []map[string]any) int {
	return agentcontext.ConversationTurnCount(cloudAgentHistoryMessages(messages))
}

func cloudAgentContextFacts(events []cloudAgentEvent) []map[string]any {
	facts := make([]agentcontext.EventFact, len(events))
	for index, event := range events {
		facts[index] = agentcontext.EventFact{Type: event.Type, Seq: int64(event.Seq), Payload: contextMetricJSON(event.Payload)}
	}
	raw, err := agentcontext.CompactionEventFacts(facts)
	if err != nil {
		panic(err)
	}
	result := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		result = append(result, contextMetricResult(item, nil))
	}
	return result
}
func cloudAgentJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(raw)
}

func cloudAgentPrepareNativeCompaction(raw json.RawMessage, tokens int, source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry) (*cloudAgentPiNativeCompaction, error) {
	sourceRaw, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	native, updated, err := pi.PreparedNativeSource(raw, tokens, sourceRaw, branch)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(updated, source); err != nil {
		return nil, err
	}
	return native, nil
}

func cloudAgentNativeCompactionView(c *cloudAgentContextCompaction) (*PiContextCompactionView, error) {
	if c == nil {
		return nil, pi.ErrOwnerUnavailable
	}
	return pi.NativeCompactionView(*piCompactionBoundary(c), c.PiNative)
}

func (s *Host) piNativeCompactionRun(userID, runID, owner, operationID string) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, cloudAgentRuntime{}, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil, cloudAgentRuntime{}, kernel.Forbidden("Agent 运行已结束")
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, state, err
	}
	c := state.ContextCompaction
	if c == nil || c.PiOperationID != operationID || c.PiNative == nil {
		return nil, state, kernel.NotFound("Pi 原生压缩操作不存在")
	}
	session, _, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return nil, state, err
	}
	if err := pi.ValidateNativeSession(piCompactionSession(session), *piCompactionBoundary(c), runID); err != nil {
		return nil, state, err
	}
	return run, state, nil
}

func (s *Host) PiNativeContextCompactionModel(userID, runID, owner, operationID string, input PiNativeCompactionModelRequest) (*PiNativeCompactionModelView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	native := state.ContextCompaction.PiNative
	return pi.ExecuteNativeModel(native, input, pi.NativeModelPorts{Read: s.piNativeTaskReader(userID), Enqueue: func(request pi.NativeModelRequest, fingerprint string) (pi.NativeCall, error) {
		return s.piEnqueueNativeCompactionCall(run, &state, native, request, fingerprint)
	}})
}

// piEnqueueNativeCompactionCall records and enqueues a new native summary
// sub-call, and returns the call with the task ID set by the enqueue.
func (s *Host) piEnqueueNativeCompactionCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, native *cloudAgentPiNativeCompaction, input PiNativeCompactionModelRequest, fingerprint string) (cloudAgentPiNativeCall, error) {
	raw, err := pi.PlanNativeCall(native, input, fingerprint, pi.NativeModelSelection{ChannelID: state.Request.ChannelID, ChannelModelKey: state.Request.ChannelModelKey, Model: state.Request.Model}, s.piNativeTaskReader(run.UserID))
	if err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	var taskInput map[string]any
	if err := json.Unmarshal(raw, &taskInput); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	req := CreateTaskRequest{ProjectID: agentTaskProjectID(state.Request), Type: "canvas_text", Operation: cloudAgentContextCompactionOperation,
		Prompt: input.Prompt, Model: state.Request.Model, LogicalModelID: state.Request.LogicalModelID, Input: taskInput}
	if err := s.enqueueCloudAgentTask(run, state, req, nil); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	return native.Calls[input.CallID], nil
}

func piNativeTaskView(task *model.Task) pi.NativeTask {
	return pi.NativeTask{ID: task.ID, Status: string(task.Status), Result: json.RawMessage(task.ResultJSON)}
}
func (s *Host) piNativeTaskReader(userID string) func(string) (pi.NativeTask, error) {
	return func(id string) (pi.NativeTask, error) {
		task, err := s.repo.TaskForUser(userID, id)
		if err != nil {
			return pi.NativeTask{}, err
		}
		return piNativeTaskView(task), nil
	}
}

func (s *Host) PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input PiNativeCompactionComplete) (*PiContextCompactionView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	c := state.ContextCompaction
	err = pi.FinishNative(c.PiNative, input, pi.NativeFinishPorts{Read: s.piNativeTaskReader(userID), Checkpoint: func(prep pi.NativePreparation, result pi.NativeSummaries, request pi.NativeComplete) (agentcontext.Checkpoint, string, string, error) {
		return piNativeCompactionCheckpoint(&state, prep, result.Texts, result.Failed, request)
	}, Save: func() error {
		c.Status = "ready"
		return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return cloudAgentSave(current, &state)
		})
	}})
	if err != nil {
		return nil, err
	}
	return cloudAgentNativeCompactionView(c)
}

// piNativeCompactionCheckpoint builds the bounded checkpoint and its mode: the
// verified native summary, or the server fallback when a sub-call failed.
func piNativeCompactionCheckpoint(state *cloudAgentRuntime, prep piNativePreparation, texts map[string]string, failed bool, input PiNativeCompactionComplete) (agentcontext.Checkpoint, string, string, error) {
	return pi.BuildNativeCheckpoint(prep, texts, failed, input, state.ContextCompaction.TurnCount, state.CreativeAnchor.UserPrompt, pi.NativeCheckpointPorts{Fallback: func() agentcontext.Checkpoint { return cloudAgentFallbackCheckpoint(state) }, Bound: cloudAgentBoundCheckpoint})
}

func cloudAgentActivatedCategories(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentActivatedCategories(view)
}
func cloudAgentAdvertisedTool(state *cloudAgentRuntime, name string) (map[string]any, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdvertisedTool(view, name)
}
func cloudAgentAdvertisedToolNames(req CloudAgentRequest) []string {
	return canvasruntime.CloudAgentAdvertisedToolNames(cloudAgentToolRequest(req))
}
func cloudAgentPlatformToolNames() map[string]bool {
	return canvasruntime.CloudAgentPlatformToolNames(cloudAgentToolRequest(CloudAgentRequest{}).Environment)
}
func cloudAgentReadOnlyDirectorWrite(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadOnlyDirectorWrite(view, call)
}
func cloudAgentScrubModelToolResult(state *cloudAgentRuntime, toolName string, result any) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentScrubModelToolResult(view, toolName, result)
}
func cloudAgentSnapshotFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentSnapshotFeedback(view, call, detail)
}
func cloudAgentToolAdvertisedForRun(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolAdvertisedForRun(view, name)
}
func cloudAgentToolErrorClass(req CloudAgentRequest, call cloudAgentCall, err error, allowed bool) (string, bool, string) {
	return canvasruntime.CloudAgentToolErrorClass(cloudAgentToolRequest(req), call, err, allowed)
}
func cloudAgentToolInScope(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolInScope(view, name)
}
func cloudAgentToolParameterContracts(name string, schema map[string]any) {
	canvasruntime.CloudAgentToolParameterContracts(cloudAgentSchemaHost{}, name, schema)
}
func cloudAgentTrackToolRepair(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error, payload map[string]any) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentTrackToolRepair(runID, view, call, result, err, payload)
}
func validateCloudAgentRuntimeEnvironmentConflicts(state *cloudAgentRuntime) error {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.ValidateCloudAgentRuntimeEnvironmentConflicts(view)
}

// Shortplay asset tools bridge shared Agent tool dispatch to the shortplay
// business port; the shortplay service keeps canvas ownership checks.

type shortplayAgentAsset = shortplay.AgentAsset

func cloudAgentListShortplayAssets(port runops.BusinessReadPort, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if port == nil {
		return nil, runops.ErrUnavailable
	}
	if state == nil || strings.TrimSpace(state.Request.CanvasID) == "" {
		return nil, kernel.BadAuthRequest("短剧资产工具需要当前画布")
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
func applyCloudAgentShortplayAsset(port runops.BusinessReadPort, userID, canvasID string, call cloudAgentCall) (any, error) {
	if port == nil {
		return nil, runops.ErrUnavailable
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
