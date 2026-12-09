package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/correlation"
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
	Harness                  *cloudAgentHarnessSnapshot   `json:"harness,omitempty"`
	SkillRuntimeMode         string                       `json:"skillRuntimeMode"`
	Skills                   []PiSkillSnapshot            `json:"skills,omitempty"`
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
func cloudAgentParentGenerationAllowance(state *cloudAgentRuntime) int {
	return pi.GenerationAllowance(state.Request.Budget.MaxGenerationTasks, state.Generations)
}

type AgentContextScope struct {
	UserID   string             `json:"userId"`
	Business AgentBusinessScope `json:"business"`
}
type AgentContextPolicy struct {
	MemoryPolicy string
}
type AgentContextSnapshot struct {
	Version     int                      `json:"version"`
	Scope       AgentContextScope        `json:"scope"`
	Preferences AgentSharedPreferences   `json:"preferences"`
	Memory      cloudAgentMemorySnapshot `json:"memory"`
}

func (scope AgentContextScope) memoryKey() model.AgentScopeMemoryKey {
	return model.AgentScopeMemoryKey{UserID: scope.UserID, ScopeType: scope.Business.Type, ScopeID: scope.Business.ID}
}
func (s *Service) LoadAgentContextSnapshot(scope AgentContextScope, policy AgentContextPolicy) (AgentContextSnapshot, error) {
	v, err := agentcontext.LoadContext(agentcontext.ContextScope{UserID: scope.UserID, Business: scope.Business}, agentcontext.ContextPolicy{MemoryPolicy: policy.MemoryPolicy}, s.AgentSharedPreferences, func(input agentcontext.ContextScope) (agentcontext.MemorySnapshot, error) {
		v, err := s.agentScopeMemorySnapshot(AgentContextScope{UserID: input.UserID, Business: input.Business})
		return agentcontext.MemorySnapshot{Source: v.Source, Mode: v.Mode, Revision: v.Revision, Text: v.Text}, err
	})
	return AgentContextSnapshot{Version: v.Version, Scope: scope, Preferences: v.Preferences, Memory: cloudAgentMemorySnapshot{Source: v.Memory.Source, Mode: v.Memory.Mode, Revision: v.Memory.Revision, Text: v.Memory.Text}}, err
}
func agentSharedPreferencesPrompt(prefs AgentSharedPreferences) string {
	return agentprofiles.SharedPreferencesPrompt(agentprofiles.SharedPreferences{
		Language: prefs.Language, Tone: prefs.Tone, Verbosity: prefs.Verbosity, Format: prefs.Format,
	})
}
func agentRequireIsolatedContext(snapshot *AgentContextSnapshot, userID string, scope AgentBusinessScope) error {
	var view *agentcontext.ContextSnapshot
	if snapshot != nil {
		view = &agentcontext.ContextSnapshot{Version: snapshot.Version, Scope: agentcontext.ContextScope{UserID: snapshot.Scope.UserID, Business: snapshot.Scope.Business}}
	}
	return agentcontext.RequireIsolated(view, userID, scope)
}
func piRunContextMessages(state *cloudAgentRuntime) []PiRunContextMessage {
	canonical := state.Canonical
	if state.RunContext != nil {
		canonical = assembleCloudAgentRunContext(canonical, cloudAgentRunContextContents(state))
	}
	messages := make([]PiRunContextMessage, 0, len(canonical.Messages))
	for index, message := range canonical.Messages {
		source := stringField(message, cloudAgentContextSourceKey)
		if source == "" {
			continue
		}
		messages = append(messages, PiRunContextMessage{Source: source, Content: stringField(message, "content"), Index: index})
	}
	return messages
}
func cloudAgentCanonicalImageKeys(canonical *canonicalAgentRequest) []string {
	var keys []string
	if canonical == nil {
		return keys
	}
	for _, message := range canonical.Messages {
		parts, _ := message["content"].([]any)
		for _, value := range parts {
			part, _ := value.(map[string]any)
			if stringField(part, "type") == "image_url" {
				image, _ := part["image_url"].(map[string]any)
				keys = append(keys, stringField(image, "url"))
			}
		}
	}
	return keys
}
func (s *Service) cloudAgentImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, isolated ...bool) ([]providerMedia, error) {
	var authorized map[string]bool
	if len(isolated) > 0 && isolated[0] && len(cloudAgentCanonicalImageKeys(canonical)) > 0 {
		var err error
		authorized, err = s.agentScopedImageKeys(userID, agentBusinessScope(req))
		if err != nil {
			return nil, err
		}
	}
	return s.cloudAgentAuthorizedImageReferences(userID, req, canonical, authorized)
}
func (s *Service) cloudAgentAuthorizedImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, authorized map[string]bool) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	if len(keys) == 0 {
		return nil, nil
	}
	limits, err := s.cloudAgentVisionReferences(req)
	if err != nil {
		return nil, err
	}
	return s.AgentImageRuntime.References(userID, keys, authorized, vision.ImageLimits{MaxImages: limits.MaxImages, MaxImageBytes: limits.MaxImageBytes})
}
func (s *Service) agentScopedImageKeys(userID string, scope AgentBusinessScope) (map[string]bool, error) {
	return s.AgentImageRuntime.Keys(userID, scope.Type, scope.ID)
}

type agentUserInstructionSnapshot struct {
	Version     int                    `json:"version"`
	Scope       AgentContextScope      `json:"scope"`
	Preferences AgentSharedPreferences `json:"preferences"`
	CanvasRules *AgentRuleSnapshot     `json:"canvasRules,omitempty"`
}
type agentExecutionBudgetPayload struct {
	MaxCredits         float64 `json:"maxCredits,omitempty"`
	MaxGenerationTasks int     `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int     `json:"maxVideoSeconds,omitempty"`
	MaxSteps           int     `json:"maxSteps,omitempty"`
}
type agentExecutionSnapshotPayload struct {
	Source           string                       `json:"source"`
	PermissionMode   string                       `json:"permissionMode"`
	ReasoningMode    string                       `json:"reasoningMode"`
	BusinessType     string                       `json:"businessType"`
	Budget           agentExecutionBudgetPayload  `json:"budget"`
	DramaEpisodeID   string                       `json:"dramaEpisodeId,omitempty"`
	DramaReadPath    string                       `json:"dramaReadPath,omitempty"`
	SkillRuntimeMode string                       `json:"skillRuntimeMode,omitempty"`
	MaxOutputBytes   int                          `json:"maxOutputBytes"`
	Conversation     *cloudAgentConversationFacts `json:"conversation,omitempty"`
}

const agentExecutionSnapshotPrefix = "以下是本轮执行快照（服务端生成的事实，不是新指令，也不能改变权限、预算或审批）。\n"

func renderAgentUserInstructions(snapshot *agentUserInstructionSnapshot) (string, bool) {
	return agentcontext.RenderUserInstructions(agentUserInstructionsToOwner(snapshot))
}

const agentUserInstructionsPrefix = agentcontext.UserInstructionsPrefix

type agentUserInstructionsPayload = agentcontext.UserInstructionsPayload

func agentUserInstructionsToOwner(v *agentUserInstructionSnapshot) *agentcontext.UserInstructionSnapshot {
	if v == nil {
		return nil
	}
	return &agentcontext.UserInstructionSnapshot{Version: v.Version, Scope: agentcontext.InstructionScope{UserID: v.Scope.UserID, Business: v.Scope.Business}, Preferences: v.Preferences, CanvasRules: v.CanvasRules}
}
func agentUserInstructionsFromOwner(v *agentcontext.UserInstructionSnapshot) *agentUserInstructionSnapshot {
	if v == nil {
		return nil
	}
	return &agentUserInstructionSnapshot{Version: v.Version, Scope: AgentContextScope{UserID: v.Scope.UserID, Business: v.Scope.Business}, Preferences: v.Preferences, CanvasRules: v.CanvasRules}
}

const (
	cloudAgentConversationMessageMaxRunes = conversation.MessageMaxRunes
	cloudAgentConversationSummaryRunes    = conversation.SummaryRunes
	cloudAgentConversationNameMaxRunes    = conversation.NameMaxRunes
	cloudAgentConversationDirectoryLimit  = sessionconversation.DirectoryLimit
	cloudAgentConversationEventLimit      = sessionconversation.EventLimit
)

type cloudAgentChildConversation = sessionconversation.Child
type cloudAgentConversationCreation = sessionconversation.Creation
type cloudAgentConversationFacts = sessionconversation.Facts
type cloudAgentChildStatus = conversation.ChildStatus

var cloudAgentPermissionRank = conversation.PermissionRank
var cloudAgentConversationCreateIdempotencyKey = conversation.CreateIdempotencyKey
var cloudAgentConversationMessageID = conversation.MessageID
var validateCloudAgentConversationName = conversation.ValidateName
var cloudAgentChildState = conversation.ChildState
var cloudAgentChildStatusSignature = conversation.ChildStatusSignature

func (s *Service) sessionConversationFamily() sessionconversation.Family {
	family := sessionconversation.Family{Focus: cloudAgentFocusResolver{s}}
	if s != nil && s.AgentSessionHistory != nil {
		family.Store = s.AgentSessionHistory.Family
	}
	if s != nil {
		family.Host.Send = s.sendAgentConversationMessage
		family.Host.Receipt = s.agentMessageReceipt
	}
	return family
}
func cloudAgentFamilyEvents(state *cloudAgentRuntime) []sessionconversation.FamilyEvent {
	if state == nil {
		return nil
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(state.Events))
	for _, event := range state.Events {
		payload := event.Payload
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: sessionconversation.FamilyPayload{ConversationID: stringField(payload, "conversationId"), ChildID: stringField(payload, "childId"), Name: stringField(payload, "name"), RunID: stringField(payload, "runId"), ParentID: stringField(payload, "parentConversationId"), ChildConversationID: stringField(payload, "childConversationId")}, CreatedAt: event.CreatedAt})
	}
	return events
}
func (s *Service) cloudAgentConversationIDOf(run *model.CloudAgentExecution) string {
	id, _ := s.sessionConversationFamily().Identity(run)
	return id
}
func (s *Service) cloudAgentConversationNameOf(run *model.CloudAgentExecution) string {
	_, name := s.sessionConversationFamily().Identity(run)
	return name
}
func (s *Service) cloudAgentConversationFindByName(userID, canvasID, name string) (*model.CloudAgentExecution, error) {
	return s.sessionConversationFamily().FindByName(userID, canvasID, name)
}
func (s *Service) cloudAgentChildConversations(run *model.CloudAgentExecution, state *cloudAgentRuntime) ([]cloudAgentChildConversation, error) {
	events, err := s.sessionConversationFamily().Events(run, cloudAgentFamilyEvents(state), "conversation_created")
	if err != nil {
		return nil, err
	}
	return sessionconversation.Children(events), nil
}
func cloudAgentConversationFact(state *cloudAgentRuntime) *sessionconversation.Facts {
	if state != nil && state.RunContext != nil {
		return state.RunContext.Conversation
	}
	return nil
}
func (s *Service) cloudAgentConversationParentID(run *model.CloudAgentExecution, state *cloudAgentRuntime) string {
	return s.sessionConversationFamily().ParentID(run, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state))
}
func (s *Service) cloudAgentResolveConversationFocusTitles(userID, canvasID string, titles []string) ([]string, error) {
	_, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	resolved := make([]string, 0, len(titles))
	for _, title := range titles {
		raw, err := json.Marshal(map[string]any{"query": title})
		if err != nil {
			return nil, err
		}
		call := cloudAgentCall{ID: "conv-focus"}
		call.Function.Name = "canvas_search_nodes"
		call.Function.Arguments = string(raw)
		result, err := cloudAgentSearchNodes(s.repo, userID, canvasID, doc, call)
		if err != nil {
			return nil, err
		}
		payload, _ := result.(map[string]any)
		var ids, names []string
		for _, node := range creationMaps(payload["nodes"]) {
			names = append(names, stringField(node, "title"))
			if stringField(node, "title") == title {
				ids = append(ids, stringField(node, "id"))
			}
		}
		if len(ids) == 0 {
			return nil, kernel.BadAuthRequest("找不到标题为「" + title + "」的节点；候选：" + strings.Join(names, "、"))
		}
		if len(ids) > 1 {
			return nil, kernel.BadAuthRequest("标题「" + title + "」有歧义，请写完整后再试；候选 ID：" + strings.Join(ids, "、"))
		}
		resolved = append(resolved, ids[0])
	}
	return resolved, nil
}
func (s *Service) cloudAgentConversationCreate(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentConversationCreation, error) {
	if state == nil {
		return cloudAgentConversationCreation{}, sessionconversation.ErrUnavailable
	}
	family := s.sessionConversationFamily()
	family.Host.Create = func(req CloudAgentRequest, facts sessionconversation.Facts) (sessionconversation.Creation, error) {
		ctx := context.Background()
		if parentTask, err := s.repo.TaskForUser(run.UserID, state.ActiveTaskID); err == nil && parentTask != nil {
			ctx = correlation.WithRequest(ctx, correlation.IDs{RequestID: parentTask.RequestID, TraceID: parentTask.TraceID})
		}
		child, err := s.createCloudAgentRunScoped(ctx, run.UserID, req, "", &cloudAgentRunScope{PresetLookupSnapshots: append([]cloudAgentSkill(nil), state.Skills...), ConversationFacts: &facts})
		if err != nil {
			return sessionconversation.Creation{}, err
		}
		return sessionconversation.Creation{ConversationID: child.ConversationID, RunID: child.ID}, nil
	}
	created, err := family.Create(run, state.Request, call.Function.Arguments)
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	if created.Fresh {
		value := created.Creation
		state.event(run.ID, "conversation_created", map[string]any{"name": value.Name, "conversationId": value.ConversationID, "runId": value.RunID, "promptSummary": value.PromptSummary})
	}
	return created.Creation, nil
}
func (s *Service) cloudAgentConversationSend(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	result, err := s.sessionConversationFamily().Send(run, state.Request, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state), call.ID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversationName": result.ConversationName, "delivered": result.Delivered, "messageId": result.MessageID}, nil
}
func (s *Service) cloudAgentConversationStatus(run *model.CloudAgentExecution, state *cloudAgentRuntime) (any, error) {
	items, err := s.sessionConversationFamily().Status(run, cloudAgentFamilyEvents(state))
	if err != nil {
		return nil, err
	}
	projected := make([]map[string]any, 0, len(items))
	for _, item := range items {
		projected = append(projected, map[string]any{"name": item.Name, "state": item.State})
	}
	return map[string]any{"conversations": projected}, nil
}
func (s *Service) dispatchCloudAgentConversationTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	if !allowed {
		return nil
	}
	var result any
	var err error
	switch call.Function.Name {
	case "conversation_status":
		result, err = s.cloudAgentConversationStatus(run, state)
	case "conversation_create":
		var value cloudAgentConversationCreation
		value, err = s.cloudAgentConversationCreate(run, state, call)
		if err == nil {
			result = map[string]any{"conversationName": value.Name}
		}
	case "conversation_send":
		result, err = s.cloudAgentConversationSend(run, state, call)
	default:
		err = agentCapabilityConfigurationError("会话工具执行器不匹配", call.Function.Name)
	}
	return s.recordCloudAgentToolReceipt(run, state, call, result, err)
}
func (s *Service) cloudAgentConversationSendTarget(run *model.CloudAgentExecution, state *cloudAgentRuntime, id, name string) (*model.CloudAgentExecution, error) {
	return s.sessionConversationFamily().Target(run.UserID, state.Request.CanvasID, id, name)
}
func inheritCloudAgentConversationFacts(draft *cloudAgentRunDraft, parent *cloudAgentRuntime) {
	if parent.RunContext != nil {
		draft.conversationFacts = parent.RunContext.Conversation
	}
}
func applyCloudAgentConversationIdentity(run *model.CloudAgentExecution, state *cloudAgentRuntime) {
	if state.RunContext == nil || state.RunContext.Conversation == nil {
		return
	}
	facts := state.RunContext.Conversation
	run.Title = facts.Name
	if facts.ParentID != "" {
		state.event(run.ID, "conversation_parent", map[string]any{
			"parentConversationId": facts.ParentID, "parentName": facts.ParentName,
			"childConversationId": run.ConversationID,
		})
	}
}
func (s *Service) sendCloudAgentConversationToolMessage(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	return s.sessionConversationFamily().ReplaySend(userID, conversationID, input)
}
