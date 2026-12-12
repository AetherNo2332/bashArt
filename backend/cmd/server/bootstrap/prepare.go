package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/prompts"
	providertext "yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/systeminfo"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

func ensureBuiltinWorkbenchCatalog(repo *repository.Repository) error {
	return workbench.New(repo, nil, nil).EnsureBuiltinCatalog()
}

func prepareTaskServices(svc *Host, repo *repository.Repository, dataDir string) error {
	repo = svc.HostRepository()
	if repo == nil {
		return errors.New("configured host repository unavailable")
	}
	settings, err := newSettingsRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = settings.Secrets, settings.OSS, settings.Search
	if err := composeFoundation(repo, svc, dataDir); err != nil {
		return err
	}
	if err := prepareStep17AgentFoundation(repo, svc, dataDir); err != nil {
		return err
	}
	analyticsRuntime, err := newAnalyticsRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.AnalyticsApplication = analyticsRuntime
	appearanceRuntime, drawingRuntime, err := newAppearanceRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.AppearanceRuntime, svc.DrawingRuntime = appearanceRuntime, drawingRuntime
	if svc.SettingsSecrets == nil {
		return errors.New("settings runtime unavailable")
	}
	if svc.AnalyticsApplication == nil {
		return errors.New("analytics runtime unavailable")
	}
	canvasRuntime, err := newCanvasRuntime(repo, svc, svc.CanvasRealtime)
	if err != nil {
		return err
	}
	if err := svc.SetCanvasRuntime(canvasRuntime.Commands, canvasRuntime.Tasks, canvasRuntime.Sink, canvasRuntime.Router, canvasRuntime.Domain, canvasRuntime.Host, canvasRuntime.Hub); err != nil {
		return err
	}
	svc.CanvasStoryboard = canvasRuntime.Storyboard
	svc.SubmitCanvasStoryboardInTx = canvasRuntime.SubmitStoryboardInTx
	playbackRuntime, processingRuntime, mediaBillingRuntime, err := newMediaRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.PlaybackRuntime, svc.VideoProcessingRuntime, svc.MediaBillingRuntime = playbackRuntime, processingRuntime, mediaBillingRuntime
	characterLocker := &sync.Mutex{}
	projectRuntime, err := newProjectRuntime(repo, svc, characterLocker)
	if err != nil {
		return err
	}
	svc.ProjectRuntime, svc.ProjectLegacy = projectRuntime, projectmod.NewService(repo)
	svc.ProjectWriterForStore = newProjectWriterForStore(svc, characterLocker)
	if err := prepareExtractedDomains(repo, svc); err != nil {
		return err
	}
	svc.Process.AddStarters(canvasRuntime.StartWorkers)
	if err := composeModelRuntime(repo, svc); err != nil {
		return err
	}
	if err := composeStorageDomains(repo, svc, dataDir); err != nil {
		return err
	}
	if err := canvasRuntime.BindResourceOwners(svc.ResourceService, svc.StorageApplication); err != nil {
		return err
	}
	if err := composeChannelRuntime(repo, svc); err != nil {
		return err
	}
	admin, err := newAdminRuntime(repo, adminOptions{
		DataDir:             dataDir,
		ChannelAdmin:        svc.ChannelRuntime.Legacy,
		Auth:                svc.AuthApplication,
		Analytics:           svc.AnalyticsApplication,
		Credits:             svc.BillingApplication,
		Groups:              adminGroups{svc.GroupService},
		StorageLocker:       svc.ResourceStorageLocker(),
		SkillDefaultsLocker: &sync.Mutex{},
		IndexContextBytes:   svc.AdminDefaultSkillIndexBytes,
		SelectedSkills:      svc.AdminSelectedDefaultSkills,
		RuntimePolicy:       svc.Platform().RuntimePolicy,
		Media:               svc.ResourceService,
		AppearanceReferences: func(ids []string) []adminstorage.ResourceReferencesGroup {
			return adminAppearanceReferences(svc.AppearanceRuntime, ids)
		},
		KickDeletionJobs: func(limit int) {
			svc.Process.Worker().GoTask(func() { svc.ResourceService.DrainResourceDeletionJobs(limit) })
		},
		Performance: systeminfo.RuntimePorts{Validate: svc.ValidateRuntime, ActiveTasks: svc.Process.ActiveTaskCount, ClearCaches: svc.ClearAdminMemoryCaches},
		Coordinator: svc.PlatformCoordinator(),
		SyncChannelModelNames: func(id string) error {
			channel, err := repo.AdminSystemChannel(id)
			if err != nil {
				return err
			}
			return svc.ChannelRuntime.SyncChannelModelNames(channel.ID)
		},
		InvalidateRouteCatalog: svc.ModelRuntime.InvalidateRouteCatalog,
	})
	if err != nil {
		return err
	}
	svc.AdminAccounts, svc.AgentDefaultSkills, svc.APICallRecording = admin.Users, admin.Skills, admin.Recording
	svc.AdminAuditView, svc.AdminLoginLogService, svc.AdminResourceService = admin.Audit, admin.LoginLogs, admin.Storage
	svc.AdminModelHealth, svc.AdminPerformance, svc.AdminUpdates = admin.Health, admin.Performance, admin.Updates
	if err := composeContentRuntimes(repo, svc, dataDir); err != nil {
		return err
	}
	return prepareTaskExecutionServices(svc, repo, dataDir)
}

func prepareTaskExecutionServices(svc *Host, repo *repository.Repository, dataDir string) error {
	generationExecution, media, fallback, workflow, err := composeGenerationExecution(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.TaskMediaRuntime = media
	svc.GeneratedMediaFallback = fallback
	svc.GenerationExecution = generationExecution
	svc.WorkflowApplication = workflow
	if err := composeSupportRuntime(repo, svc, dataDir); err != nil {
		return err
	}
	taskRuntime, err := newTaskRuntime(svc, repo, time.Now)
	if err != nil {
		return err
	}
	svc.SetTaskControl(taskRuntime.Control)
	svc.TaskCenter = taskRuntime.Center
	execution, err := execution(svc)
	if err != nil {
		return err
	}
	if err := composeTaskRuntime(taskBootstrapOptions{Repository: repo, Service: svc, Generation: func() *generationRuntime { return execution }, AgentOperation: svc.AgentTaskModelOperation, AgentTimeoutMessage: svc.AgentTaskTimeoutMessage(), Delivery: taskRuntime}); err != nil {
		return err
	}
	if err := prepareStep17MediaFoundation(repo, svc); err != nil {
		return err
	}
	if err := initializeBuiltinCatalogs(svc, repo, dataDir); err != nil {
		return err
	}
	logLegacyStorageMigration(svc)
	return nil
}

func logLegacyStorageMigration(svc *Host) {
	summary, err := svc.MigrateLegacyStorage()
	if err != nil {
		slog.Warn("storage migration skipped after error", "error", err)
		return
	}
	if summary.Backup != "" {
		slog.Info("storage migration completed", "tasks", summary.Tasks, "assets", summary.Assets, "projects", summary.Projects, "backup", summary.Backup)
	}
}

func initializeBuiltinCatalogs(svc *Host, repo *repository.Repository, dataDir string) error {
	if err := svc.EnsureSystemChannelModels(); err != nil {
		return err
	}
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		return err
	}
	if err := prompts.New(repo, nil).EnsureDefaultPromptTemplates(); err != nil {
		return err
	}
	if _, err := svc.EnsureBundledEcommerceKnowledge(); err != nil {
		return err
	}
	if err := svc.EnsureBuiltinProjectWorkflowTemplate(); err != nil {
		return err
	}
	skillCatalog := skills.New(repo, dataDir, nil)
	if err := skillCatalog.EnsureBuiltinSkills(); err != nil {
		return err
	}
	if err := svc.EnsureBuiltinAgentSkillDefaults(); err != nil {
		return err
	}
	if err := skillCatalog.EnsureSkillPackages(); err != nil {
		return err
	}
	if err := tools.EnsureBuiltinTools(repo); err != nil {
		return err
	}
	if err := ensureBuiltinWorkbenchCatalog(repo); err != nil {
		return err
	}
	// Initialize the shipped domains and industry dictionary before accepting
	// requests so a failed upgrade cannot serve an incomplete knowledge catalog.
	if report, err := svc.EnsureBuiltinEcommerceKnowledge(); err != nil {
		return fmt.Errorf("initialize builtin ecommerce knowledge: %w", err)
	} else {
		slog.Info("builtin ecommerce knowledge ready", "shipped", report.Shipped, "inserted", len(report.Inserted), "updated", len(report.Updated), "unchanged", report.Unchanged, "preservedLocal", len(report.PreservedLocal))
	}
	if report, err := svc.EnsureIndustryTaxonomyKnowledge(); err != nil {
		return fmt.Errorf("initialize industry taxonomy knowledge: %w", err)
	} else {
		slog.Info("industry taxonomy ready", "shipped", report.Shipped, "inserted", report.Inserted, "installed", report.AlreadyInstalled)
	}
	return nil
}

// Prepare installs the same domain graph used by the executable before any
// request or worker starts. It is also the integration-fixture composition path.
func Prepare(svc *Host, repo *repository.Repository, dataDir string) error {
	if svc == nil || repo == nil {
		return errors.New("bootstrap host and repository required")
	}
	if svc.HostRepository() != repo {
		return errors.New("bootstrap repository authority differs")
	}
	if svc.dataDir != dataDir {
		return errors.New("bootstrap data directory differs")
	}
	if svc.Process.Prepared() {
		return nil
	}
	if err := prepareTaskServices(svc, repo, dataDir); err != nil {
		return err
	}
	svc.Process.MarkPrepared()
	return nil
}

func cloudAgentBudgetSelection(request CloudAgentRequest) agentcontext.BudgetSelection {
	return agentcontext.BudgetSelection{LogicalModelID: request.LogicalModelID, ChannelID: request.ChannelID, ChannelModelKey: request.ChannelModelKey}
}

type cloudAgentBudgetHost struct {
	stepOutput      func() (int, error)
	channelCapacity func(channel, key string) (agentcontext.TextCapacity, bool)
	logicalRoutes   func(id string) ([]agentruntime.RouteCapacity, error)
}

func (h cloudAgentBudgetHost) StepOutputLimit() (int, error) { return h.stepOutput() }
func (h cloudAgentBudgetHost) ChannelCapacity(channel, key string) (agentcontext.TextCapacity, bool) {
	return h.channelCapacity(channel, key)
}
func (h cloudAgentBudgetHost) LogicalRouteCapacities(id string) ([]agentruntime.RouteCapacity, error) {
	return h.logicalRoutes(id)
}
func (s *Host) newCloudAgentBudgetHost() cloudAgentBudgetHost {
	return cloudAgentBudgetHost{
		stepOutput: func() (int, error) {
			limits, err := s.cloudAgentStepLimits()
			return limits.OutputTokens, err
		},
		channelCapacity: func(channel, key string) (agentcontext.TextCapacity, bool) {
			text := s.cloudAgentChannelTextCapability(CloudAgentRequest{ChannelID: channel, ChannelModelKey: key})
			if text == nil {
				return agentcontext.TextCapacity{}, false
			}
			return agentcontext.TextCapacity{ContextWindowTokens: text.ContextWindowTokens, MaxOutputTokens: text.MaxOutputTokens, PromptMaxChars: text.References.PromptMaxChars}, true
		},
		logicalRoutes: func(id string) ([]agentruntime.RouteCapacity, error) {
			snapshot, err := agentRouteCatalog(s.ModelRuntime)
			if err != nil || snapshot == nil {
				return nil, err
			}
			entry, ok := snapshot.Models[id]
			if !ok {
				return nil, nil
			}
			return cloudAgentRouteCapacities(entry.Routes, func(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
				return agentNormalizedCapability(s.ModelRuntime, item)
			}), nil
		},
	}
}

func (s *Host) cloudAgentContextBudgetForRequest(request CloudAgentRequest) cloudAgentContextBudget {
	if s == nil || s.repo == nil {
		return defaultCloudAgentContextBudget()
	}
	return agentcontext.RequestBudget(s.newCloudAgentBudgetHost(), cloudAgentBudgetSelection(request))
}
func (s *Host) cloudAgentChannelTextCapability(request CloudAgentRequest) *generation.TextCapabilityConfig {
	if s == nil || s.repo == nil {
		return nil
	}
	if strings.TrimSpace(request.ChannelID) == "" || strings.TrimSpace(request.ChannelModelKey) == "" {
		return nil
	}
	channelModel, err := s.repo.ChannelModelByKeyIncludingDisabled(request.ChannelID, request.ChannelModelKey)
	if err != nil || channelModel == nil {
		return nil
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil {
		return nil
	}
	return config.Text
}

// cloudAgentRouteFacts 把缓存路由投影为 runtime 的中立事实；resolver 与 facts
// 必须来自同一份 routes，Index 是该契约的一部分。
func cloudAgentRouteFacts(routes []logicalmodel.CachedLogicalRoute) []agentruntime.LogicalRouteFact {
	facts := make([]agentruntime.LogicalRouteFact, len(routes))
	for i, route := range routes {
		facts[i] = agentruntime.LogicalRouteFact{Capability: route.CapabilitySpec.Capability, Index: i}
	}
	return facts
}

func cloudAgentRouteCapacityResolver(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error)) agentruntime.RouteCapacityResolver {
	if normalize == nil {
		return nil
	}
	return func(fact agentruntime.LogicalRouteFact) (agentruntime.RouteCapacity, bool) {
		if fact.Index < 0 || fact.Index >= len(routes) {
			return agentruntime.RouteCapacity{}, false
		}
		item := routes[fact.Index].ChannelModel
		config, err := normalize(&item)
		if err != nil || config == nil || config.Text == nil {
			return agentruntime.RouteCapacity{}, false
		}
		return agentruntime.RouteCapacity{ContextWindowTokens: config.Text.ContextWindowTokens, MaxOutputTokens: config.Text.MaxOutputTokens}, true
	}
}

func cloudAgentRouteCapacities(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error)) []agentruntime.RouteCapacity {
	return agentruntime.LogicalRouteCapacities(cloudAgentRouteFacts(routes), cloudAgentRouteCapacityResolver(routes, normalize))
}

var cloudAgentEstimatedTokens = agentruntime.EstimatedTokens

func cloudAgentRequestEstimatedTokens(request *canonicalAgentRequest) (int, error) {
	return agentruntime.EstimatedRequestTokens(request)
}

func textVisionSupported(config *generation.TextCapabilityConfig) bool {
	if config == nil {
		return false
	}
	if config.VisionSupported != nil {
		return *config.VisionSupported
	}
	return config.References.MaxImages > 0
}

type cloudAgentReadBudget = agentruntime.ReadBudget
type cloudAgentCallLimits = agentruntime.CallLimits

const (
	cloudAgentStepMaxOutputTokens     = agentruntime.DefaultRuntimeAgentStepOutputTokens
	cloudAgentStepBoostFallbackTokens = agentruntime.StepBoostFallbackOutputTokens
)

type cloudAgentStepLimits struct {
	CallLimits   cloudAgentCallLimits
	OutputTokens int
	Timeout      time.Duration
}

func (s *Host) cloudAgentStepLimits() (cloudAgentStepLimits, error) {
	policy, err := s.Platform().RuntimeConcurrencySetting()
	if err != nil {
		return cloudAgentStepLimits{}, err
	}
	owner := agentruntime.ResolveStepLimits(agentruntime.StepPolicy{OutputTokens: policy.AgentStepMaxOutputTokens, TimeoutSeconds: policy.AgentStepTimeoutSeconds, TextTimeoutMinutes: policy.TextTimeoutMinutes, Calls: agentruntime.CallLimits(cloudAgentCallLimitsForPolicy(policy))})
	return cloudAgentStepLimits{CallLimits: cloudAgentCallLimits(owner.CallLimits), OutputTokens: owner.OutputTokens, Timeout: owner.Timeout}, nil
}

func cloudAgentStepOutputBudget(limits cloudAgentStepLimits, boosted bool) int {
	return agentruntime.StepOutputBudget(limits.OutputTokens, boosted)
}

func (state *cloudAgentRuntime) readBudget() cloudAgentReadBudget {
	return state.callLimits().ReadBudget(state.ReadToolCalls)
}

func (state *cloudAgentRuntime) callLimits() cloudAgentCallLimits {
	if state == nil {
		return (cloudAgentCallLimits{}).WithDefaults()
	}
	return state.CallLimits.WithDefaults()
}

type cloudAgentContextFit struct{ request *canonicalAgentRequest }

func (h cloudAgentContextFit) EstimatedTokens() (int, error) {
	return cloudAgentRequestEstimatedTokens(h.request)
}
func (h cloudAgentContextFit) MessageCount() int { return len(h.request.Messages) }
func (h cloudAgentContextFit) Role(index int) string {
	return stringField(h.request.Messages[index], "role")
}
func (h cloudAgentContextFit) Remove(start, end int) {
	h.request.Messages = append(h.request.Messages[:start:start], h.request.Messages[end:]...)
}
func fitCloudAgentModelContext(request *canonicalAgentRequest, maxTokens int) error {
	return agentcontext.FitModelContext(cloudAgentContextFit{request}, maxTokens)
}

func cloudAgentHistoryMessages(messages []map[string]any) []agentcontext.HistoryMessage {
	result := make([]agentcontext.HistoryMessage, 0, len(messages))
	for _, message := range messages {
		content, valid := message["content"].(string)
		source, _ := message[cloudAgentContextSourceKey].(string)
		_, hasCalls := message["tool_calls"]
		result = append(result, agentcontext.HistoryMessage{Role: stringField(message, "role"), Content: content,
			ContentValid: valid, Source: source, Transient: isTransientAgentContextSource(source), HasToolCalls: hasCalls})
	}
	return result
}
func cloudAgentCompleteTurnTail(messages []map[string]any, pairs int) []providerTextMessage {
	return agentcontext.CompleteTurnTail(cloudAgentHistoryMessages(messages), pairs)
}

var cloudAgentCheckpointHistory = agentcontext.CheckpointHistory

func cloudAgentLegacyHistory(messages []map[string]any, currentPrompt string) []providerTextMessage {
	return agentcontext.LegacyHistory(cloudAgentHistoryMessages(messages), currentPrompt)
}

type cloudAgentPiCompactionSource struct {
	Messages           []map[string]any
	MessageEntryIDs    []string
	FirstKeptEntryID   string
	FirstKeptIndex     int
	ActiveLeafID       string
	SourceDigest       string
	SourceBytes        int
	CompactedTurnCount int
}
type cloudAgentPiCompactionEntry = pi.CompactionEntry

func cloudAgentPiActiveBranch(entries []model.CloudAgentPiEntry, leaf string) ([]cloudAgentPiCompactionEntry, error) {
	rows := make([]pi.EntryRow, 0, len(entries))
	for _, row := range entries {
		rows = append(rows, pi.EntryRow{EntryID: row.EntryID, ParentID: row.ParentID, EntryJSON: row.EntryJSON})
	}
	return pi.ActiveCompactionBranch(rows, leaf)
}
func cloudAgentPiCompactionSourceForBranch(branch []cloudAgentPiCompactionEntry, leaf string, keepTokens int) (cloudAgentPiCompactionSource, error) {
	var source cloudAgentPiCompactionSource
	raw, err := pi.CompactionSourceForBranch(branch, leaf, keepTokens, pi.CompactionRules{KeepPairs: cloudAgentContextKeepPairs, IsTransient: isTransientAgentContextSource})
	if err != nil {
		return source, err
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		return source, err
	}
	return source, nil
}
func cloudAgentPiHasToolCalls(value any) bool {
	switch calls := value.(type) {
	case []any:
		return len(calls) > 0
	case []map[string]any:
		return len(calls) > 0
	default:
		return false
	}
}

const cloudAgentContinuationEventLimit = 1000
const cloudAgentContinuationChangeLimit = 12
const cloudAgentContinuationKind = conversation.HandoffKind
const cloudAgentContinuationNodeIDRunes = 64
const cloudAgentContinuationFrameBytes = conversation.HandoffFrameBytes

type cloudAgentContinuationChange = conversation.HandoffChange
type cloudAgentContinuationFrame = conversation.HandoffFrame

func cloudAgentIsDeliveredInterjection(message map[string]any, state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	events := make([]conversation.DeliveredInterjection, 0)
	for _, event := range state.Events {
		if event.Type == "user_interjection_delivered" {
			events = append(events, conversation.DeliveredInterjection{MessageID: stringValue(event.Payload["messageId"]), Text: stringValue(event.Payload["text"])})
		}
	}
	return conversation.IsDeliveredInterjection(stringField(message, "role"), stringField(message, cloudAgentContextSourceKey), stringField(message, "content"), events, state.InterjectionIDs)
}
func cloudAgentEncodeContinuationFrame(frame cloudAgentContinuationFrame) string {
	return conversation.EncodeHandoffFrame(frame)
}

type cloudAgentContinuationEvent struct {
	Type    string
	Payload map[string]any
}

func cloudAgentContinuationEvents(run *CloudAgentRun) ([]cloudAgentContinuationEvent, error) {
	if run == nil {
		return nil, nil
	}
	events := make([]cloudAgentContinuationEvent, 0, len(run.Events))
	for _, event := range run.Events {
		var payload map[string]any
		if len(event.Payload) > 0 {
			decoder := json.NewDecoder(bytes.NewReader(event.Payload))
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				return nil, fmt.Errorf("decode Agent continuation event %s/%d: %w", event.Type, event.Seq, err)
			}
		}
		events = append(events, cloudAgentContinuationEvent{Type: event.Type, Payload: payload})
	}
	return events, nil
}

func cloudAgentContinuationReply(task *model.Task, run *CloudAgentRun) (string, string, error) {
	events, err := cloudAgentContinuationEvents(run)
	if err != nil {
		return "", "", err
	}
	taskText := ""
	if task != nil && task.Status == model.TaskStatusSucceeded {
		taskText = providertext.TaskResultText(task.ResultJSON)
	}
	messages := make([]conversation.ContinuationMessage, 0)
	submitted := make([]string, 0)
	seen := map[string]bool{}
	addSubmitted := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		submitted = append(submitted, id)
	}
	for _, event := range events {
		if event.Type == "assistant_message" {
			final, _ := event.Payload["final"].(bool)
			messages = append(messages, conversation.ContinuationMessage{Text: stringValue(event.Payload["text"]), Final: final})
		}
		if event.Type == "generation_task_created" {
			addSubmitted(stringValue(event.Payload["taskId"]))
		}
		if result, ok := event.Payload["result"].(map[string]any); ok {
			if submittedFlag, _ := result["taskSubmitted"].(bool); submittedFlag {
				addSubmitted(stringValue(result["taskId"]))
			}
		}
	}
	text := conversation.ContinuationReply(taskText, messages)
	context := cloudAgentContinuationContextFromEvents(run, submitted, events)
	return text, context, nil
}
func cloudAgentContinuationContext(run *CloudAgentRun, submitted []string) string {
	events, err := cloudAgentContinuationEvents(run)
	if err != nil {
		frame := conversation.UnreadableHandoffFrame(run.ID)
		return cloudAgentRuntimeContextMarker + cloudAgentEncodeContinuationFrame(frame)
	}
	return cloudAgentContinuationContextFromEvents(run, submitted, events)
}
func cloudAgentContinuationContextFromEvents(run *CloudAgentRun, submitted []string, events []cloudAgentContinuationEvent) string {
	if run == nil {
		return ""
	}
	changes, omitted := cloudAgentContinuationChanges(events)
	frame, emit := conversation.BuildHandoffFrame(conversation.HandoffFacts{
		ParentRunID:          run.ID,
		Status:               run.Status,
		FailureMessage:       run.FailureMessage,
		FailureMessageSafe:   cloudAgentSafeUserMessage(conversation.HandoffFailureText(run.Status, run.FailureMessage)),
		SubmittedTaskIDs:     submitted,
		CanvasChanges:        changes,
		OmittedCanvasChanges: omitted,
	})
	if !emit {
		return ""
	}
	return cloudAgentRuntimeContextMarker + cloudAgentEncodeContinuationFrame(frame)
}

const agentContextVersion = agentprofiles.ContextContractVersion
const (
	agentRunContextVersion             = 1
	agentContextSourceUserInstructions = "agent_user_instructions"
	agentContextSourceExecution        = "execution_snapshot"
)

type cloudAgentRunContextSnapshot struct {
	Version          int                           `json:"version"`
	UserInstructions *agentUserInstructionSnapshot `json:"userInstructions,omitempty"`
	CanvasCatalog    string                        `json:"canvasCatalog,omitempty"`
	DramaEpisodeID   string                        `json:"dramaEpisodeId,omitempty"`
	Memory           cloudAgentMemorySnapshot      `json:"memory,omitempty"`
	Conversation     *cloudAgentConversationFacts  `json:"conversation,omitempty"`
}

type cloudAgentRunContextFacts struct {
	userID          string
	request         CloudAgentRequest
	canvasSummary   string
	contextSnapshot AgentContextSnapshot
	conversation    *cloudAgentConversationFacts
	override        *cloudAgentConversationFacts
	workspace       WorkspaceSnapshot
}

func cloudAgentRunContextForDraft(facts cloudAgentRunContextFacts) *cloudAgentRunContextSnapshot {
	v := agentcontext.FreezeDraft(agentcontext.DraftFacts[cloudAgentConversationFacts, cloudAgentMemorySnapshot]{UserID: facts.userID, Business: agentBusinessScope(facts.request), CanvasCatalog: facts.canvasSummary, DramaEpisodeID: facts.request.DramaEpisodeID, Memory: cloudAgentMemorySnapshot(facts.contextSnapshot.Memory), Conversation: facts.conversation, Override: facts.override, Preferences: facts.contextSnapshot.Preferences, WorkspaceRevision: facts.workspace.Revision, WorkspaceText: facts.workspace.AgentsMD})
	return &cloudAgentRunContextSnapshot{Version: v.Version, UserInstructions: v.UserInstructions, CanvasCatalog: v.CanvasCatalog, DramaEpisodeID: v.DramaEpisodeID, Memory: v.Memory, Conversation: v.Conversation}
}

func renderCloudAgentExecutionSnapshot(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	req := state.Request
	var conversation *cloudAgentConversationFacts
	if state.RunContext != nil {
		conversation = state.RunContext.Conversation
	}
	return agentcontext.RenderExecution(agentcontext.ExecutionPayload[cloudAgentConversationFacts]{PermissionMode: req.PermissionMode, ReasoningMode: cloudAgentReasoningMode(req), BusinessType: agentBusinessScope(req).Type, Budget: agentcontext.ExecutionBudget{MaxCredits: req.Budget.MaxCredits, MaxGenerationTasks: req.Budget.MaxGenerationTasks, MaxVideoSeconds: req.Budget.MaxVideoSeconds, MaxSteps: req.Budget.MaxSteps}, DramaEpisodeID: req.DramaEpisodeID, SkillRuntimeMode: state.SkillRuntimeMode, MaxOutputBytes: cloudAgentMaxOutputBytes, Conversation: conversation})
}
func agentUserInstructionsText(canonical canonicalAgentRequest) string {
	for _, message := range canonical.Messages {
		if stringField(message, cloudAgentContextSourceKey) == agentContextSourceUserInstructions {
			return stringField(message, "content")
		}
	}
	return ""
}
func projectCloudAgentRunContext(state *cloudAgentRuntime, canonical canonicalAgentRequest) (canonicalAgentRequest, error) {
	if state == nil || state.RunContext == nil {
		return canonical, nil
	}
	projected, err := agentcontext.ProjectRunMessageSteps(
		mediaDecode[[]json.RawMessage](contextMetricJSON(canonical.Messages), nil), cloudAgentRunContextContents(state))
	if err != nil {
		return canonical, err
	}
	original := canonical.Messages
	canonical.Messages = make([]map[string]any, len(projected))
	for index, message := range projected {
		if message.OriginalIndex >= 0 {
			canonical.Messages[index] = original[message.OriginalIndex]
		} else {
			canonical.Messages[index] = map[string]any{"role": "user", "content": message.Content, cloudAgentContextSourceKey: message.Source}
		}
	}
	return canonical, nil
}
func cloudAgentRunContextContents(state *cloudAgentRuntime) map[string]string {
	if state == nil || state.RunContext == nil {
		return map[string]string{}
	}
	return agentcontext.RunContents(state.RunContext.UserInstructions, state.RunContext.CanvasCatalog, state.RunContext.DramaEpisodeID, state.RunContext.Memory.Text, state.Memory.Text, renderCloudAgentExecutionSnapshot(state))
}

var agentContentHash = agentcontext.ContentHash
var classifyAgentContextSource = agentcontext.ClassifySource
var isTransientAgentContextSource = agentcontext.IsTransientSource

type agentContextLifecycle = agentcontext.SourceLifecycle

const (
	agentContextLifecycleConversation    = agentcontext.LifecycleConversation
	agentContextLifecycleRunSnapshot     = agentcontext.LifecycleRunSnapshot
	agentContextLifecyclePerStepSnapshot = agentcontext.LifecyclePerStepSnapshot
	agentContextLifecycleHandoff         = agentcontext.LifecycleHandoff
)

func verifyPiSystemPromptSections(request PiModelStepRequest) error {
	decoded, err := decodePiModelStepRequest(request)
	if err != nil {
		return err
	}
	sections := make([]string, 0, len(decoded.Sections))
	for _, section := range decoded.Sections {
		sections = append(sections, section.Text)
	}
	return agentcontext.VerifySystemPromptSections(sections, decoded.Canonical.SystemPrompt)
}
func agentRunContextMessageFacts(canonical canonicalAgentRequest) []agentcontext.RunContextMessage {
	facts := make([]agentcontext.RunContextMessage, 0, len(canonical.Messages))
	for _, message := range canonical.Messages {
		facts = append(facts, agentcontext.RunContextMessage{Source: stringField(message, cloudAgentContextSourceKey), Role: stringField(message, "role"), Content: stringField(message, "content")})
	}
	return facts
}
func assembleCloudAgentRunContext(canonical canonicalAgentRequest, contents map[string]string) canonicalAgentRequest {
	steps := agentcontext.AssembleRunContext(agentRunContextMessageFacts(canonical), contents)
	messages := make([]map[string]any, 0, len(steps))
	for _, step := range steps {
		if step.OriginalIndex >= 0 {
			messages = append(messages, canonical.Messages[step.OriginalIndex])
			continue
		}
		messages = append(messages, map[string]any{"role": "user", "content": step.Content, cloudAgentContextSourceKey: step.Source})
	}
	canonical.Messages = messages
	return canonical
}

const cloudAgentCompilerVersion = agentcontext.PolicyCompilerVersion
const cloudAgentWorkspaceSegmentMarker = agentcontext.WorkspaceSegmentMarker

type cloudAgentPolicySnapshot = agentcontext.PolicySnapshot
type cloudAgentContextSegment = agentcontext.PolicySegment

// cloudAgentFacadePolicy keeps the canvas facade helpers' file free of the
// platform import while preserving the upstream policy type.
type cloudAgentFacadePolicy = platform.RuntimePolicySetting

func cloudAgentRecordSystemSegment(policy *cloudAgentPolicySnapshot, key, label, text string) {
	agentcontext.RecordSystemSegment(policy, key, label, text, estimateCloudAgentTokens)
}
func cloudAgentReasoningMode(req CloudAgentRequest) string {
	return agentcontext.ReasoningMode(req.ReasoningMode)
}
func validCloudAgentReasoningMode(mode string) bool { return agentcontext.ValidReasoningMode(mode) }
func cloudAgentReasoningEnabled(mode string) bool   { return agentcontext.ReasoningEnabled(mode) }
func cloudAgentThinkingLevel(mode string, forceOff bool) string {
	return agentcontext.ThinkingLevel(mode, forceOff)
}
func cloudAgentRecordHarnessSegments(policy *cloudAgentPolicySnapshot, parts *cloudAgentHarnessSnapshot, system string) {
	if policy == nil || parts == nil {
		return
	}
	for _, segment := range agentcontext.HarnessSegments(parts.Context, system) {
		cloudAgentRecordSystemSegment(policy, segment.Key, segment.Label, segment.Text)
	}
}
func agentProfilePromptsEnabled() bool {
	return os.Getenv("CANVAS_AGENT_PROFILE_PROMPTS") == "1"
}
