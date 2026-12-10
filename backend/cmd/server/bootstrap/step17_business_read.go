package bootstrap

import (
	"context"
	"encoding/json"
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
