package app

import (
	"context"
	"encoding/json"
	"errors"

	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

type PiAgentToolSpec = pi.ToolSpec
type PiPendingContextCompaction = pi.PendingContextCompaction
type PiPendingInterjection = pi.PendingInterjection
type PiAgentSessionEntry = pi.SessionEntry
type PiAgentModelLimits = cloudAgentContextBudget
type PiRunContextMessage = pi.RunContextMessage

// PiAgentSnapshot retains runtime-owned fields until their owners migrate.
// Canonical and tool schemas are serialized at the worker boundary.
type PiAgentSnapshot struct {
	RunID                    string                       `json:"runId"`
	PiSessionID              string                       `json:"piSessionId"`
	PiSessionRevision        int64                        `json:"piSessionRevision"`
	PiSessionLeaseEpoch      int64                        `json:"piSessionLeaseEpoch"`
	PiSessionHeader          json.RawMessage              `json:"piSessionHeader"`
	PiSessionEntries         []PiAgentSessionEntry        `json:"piSessionEntries"`
	HistoricalToolReceipts   []PiHistoricalToolReceipt    `json:"historicalToolReceipts,omitempty"`
	VisionBatchBudget        *cloudAgentVisionBatchBudget `json:"visionBatchBudget,omitempty"`
	VisionRequestTail        bool                         `json:"visionRequestTail,omitempty"`
	PiActiveLeafID           string                       `json:"piActiveLeafId,omitempty"`
	UserID                   string                       `json:"userId"`
	Revision                 int64                        `json:"revision"`
	Status                   string                       `json:"status"`
	Request                  CloudAgentRequest            `json:"request"`
	ModelLimits              PiAgentModelLimits           `json:"modelLimits"`
	Canonical                json.RawMessage              `json:"canonical"`
	RunContext               []PiRunContextMessage        `json:"runContext,omitempty"`
	ActiveTask               string                       `json:"activeTaskId,omitempty"`
	LastTaskID               string                       `json:"lastTaskId,omitempty"`
	PendingToolBatch         *PiToolBatchRequest          `json:"pendingToolBatch,omitempty"`
	NoToolTaskID             string                       `json:"noToolTaskId,omitempty"`
	NoToolNudge              string                       `json:"noToolNudge,omitempty"`
	ModelFailureTaskID       string                       `json:"modelFailureTaskId,omitempty"`
	ModelFailureNudge        string                       `json:"modelFailureNudge,omitempty"`
	PendingInterjections     []PiPendingInterjection      `json:"pendingInterjections,omitempty"`
	PendingContextCompaction *PiPendingContextCompaction  `json:"pendingContextCompaction,omitempty"`
	Tools                    []PiAgentToolSpec            `json:"tools"`
	CapabilityDirectory      PiAgentCapabilityDirectory   `json:"capabilityDirectory"`
	ToolCatalog              []string                     `json:"toolCatalog"`
	PiMessages               []json.RawMessage            `json:"piMessages"`
	Opened                   []string                     `json:"openedCategories"`
	// Return the frozen Harness so a recovering worker reuses the admitted body.
	Harness          *cloudAgentHarnessSnapshot `json:"harness,omitempty"`
	SkillRuntimeMode string                     `json:"skillRuntimeMode"`
	Skills           []PiSkillSnapshot          `json:"skills,omitempty"`
}

func (s *Service) PiAgentSnapshot(userID, runID, owner string) (*PiAgentSnapshot, error) {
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

func (s *Service) piAgentSnapshot(run *model.CloudAgentExecution) (*PiAgentSnapshot, error) {
	// Repair removed wait_generations checkpoints before rebuilding the loadout.
	repaired, err := s.repairLegacyGenerationWait(run)
	if err != nil {
		return nil, err
	}
	if repaired != nil {
		run = repaired
	}
	// Completed generations contribute pending interjections to this snapshot.
	if run, err := s.settleCloudAgentGenerationsAndReload(run); err != nil {
		return nil, err
	} else if run != nil {
		return s.piAgentSnapshotSettled(run)
	}
	return s.piAgentSnapshotSettled(run)
}

// piSnapshotState refreshes the tool loadout and enforces the frozen directory
// before any worker-visible data is assembled.
func (s *Service) piSnapshotState(run *model.CloudAgentExecution) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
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

func (s *Service) piAgentSnapshotSettled(run *model.CloudAgentExecution) (*PiAgentSnapshot, error) {
	run, state, err := s.piSnapshotState(run)
	if err != nil {
		return nil, err
	}
	budget := s.cloudAgentContextBudgetForRequest(state.Request)
	// Recovery may impose a smaller ceiling even when the policy is unlimited.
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
	var visionBudget *cloudAgentVisionBatchBudget
	if state.Request.VisionEnabled {
		budget, budgetErr := s.cloudAgentVisionBatchBudget(state.Request)
		if budgetErr == nil {
			visionBudget = &budget
		}
	}
	for _, item := range state.PendingInterjections {
		pendingInterjections = append(pendingInterjections, PiPendingInterjection{ID: item.ID, Text: item.Text, Source: item.Source, CreatedAt: item.CreatedAt})
	}
	var pendingBatch *PiToolBatchRequest
	if state.PiToolBatchTaskID != "" && len(state.Calls) > 0 {
		pendingBatch = &PiToolBatchRequest{TaskID: state.PiToolBatchTaskID, Calls: state.Calls}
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

// piSnapshotToolSpecs lists the frozen catalog tools with whether the current
// permission and advertised loadout still allow each one.
func piSnapshotToolSpecs(state *cloudAgentRuntime) ([]PiAgentToolSpec, error) {
	tools := make([]PiAgentToolSpec, 0, len(state.Canonical.Tools))
	for _, item := range state.Canonical.Tools {
		function, _ := item["function"].(map[string]any)
		name := stringField(function, "name")
		parameters, _ := function["parameters"].(map[string]any)
		if name == "" || parameters == nil {
			continue
		}
		schema, err := json.Marshal(parameters)
		if err != nil {
			return nil, err
		}
		allowed := cloudAgentRunAllowsTool(state, name) && cloudAgentToolAdvertisedForRun(state, name)
		tools = append(tools, PiAgentToolSpec{
			Name: name, Description: stringField(function, "description"), Parameters: schema,
			Category: cloudAgentToolCategory(name), Allowed: allowed,
		})
	}
	return tools, nil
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

// piSnapshotNativeSkills loads the frozen native Skill snapshots. A permanently
// unavailable snapshot fails and cleans up the run before reporting the error.
func (s *Service) piSnapshotNativeSkills(run *model.CloudAgentExecution, state *cloudAgentRuntime, mode string) ([]PiSkillSnapshot, error) {
	if mode != cloudAgentSkillRuntimeNative {
		return nil, nil
	}
	nativeSkills, err := s.piNativeSkillSnapshots(run.UserID, state.Skills)
	if err == nil {
		return nativeSkills, nil
	}
	if !skills.IsPermanentFrozenSkillError(err) {
		return nil, err
	}
	message := "本轮固定的技能快照已不可用，请重新选择技能后发起新一轮"
	if failErr := s.failCloudAgent(run, state, message); failErr != nil {
		return nil, failErr
	}
	terminal, readErr := s.repo.CloudAgent(run.UserID, run.ID)
	if readErr != nil {
		return nil, readErr
	}
	if cleanupErr := s.finishCloudAgentCleanup(context.Background(), terminal); cleanupErr != nil {
		return nil, cleanupErr
	}
	return nil, kernel.BadAuthRequest(message)
}

// Retained for media and storyboard callers that still use the app runtime.
func cloudAgentParentGenerationAllowance(state *cloudAgentRuntime) int {
	return pi.GenerationAllowance(state.Request.Budget.MaxGenerationTasks, state.Generations)
}
