package bootstrap

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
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
	settings, err := newStep14SettingsRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = settings.Secrets, settings.OSS, settings.Search
	if err := prepareStep16Foundation(repo, svc, dataDir); err != nil {
		return err
	}
	if err := prepareStep17AgentFoundation(repo, svc, dataDir); err != nil {
		return err
	}
	analyticsRuntime, err := newStep14AnalyticsRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.AnalyticsApplication = analyticsRuntime
	appearanceRuntime, drawingRuntime, err := newStep15AppearanceRuntime(repo, svc, dataDir)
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
	canvasRuntime, err := newStep15CanvasRuntime(repo, svc, svc.CanvasRealtimeHub())
	if err != nil {
		return err
	}
	if err := svc.SetCanvasRuntime(canvasRuntime.Commands, canvasRuntime.Tasks, canvasRuntime.Sink, canvasRuntime.Router, canvasRuntime.Domain, canvasRuntime.Host, canvasRuntime.Hub); err != nil {
		return err
	}
	svc.CanvasStoryboard = canvasRuntime.Storyboard
	svc.SubmitCanvasStoryboardInTx = canvasRuntime.SubmitStoryboardInTx
	playbackRuntime, processingRuntime, mediaBillingRuntime, err := newStep15MediaRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.PlaybackRuntime, svc.VideoProcessingRuntime, svc.MediaBillingRuntime = playbackRuntime, processingRuntime, mediaBillingRuntime
	projectRuntime, err := newStep15ProjectRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.ProjectRuntime, svc.ProjectLegacy = projectRuntime, projectmod.NewService(repo)
	svc.ProjectWriterForStore = newStep15ProjectWriterForStore(svc)
	if err := prepareExtractedDomains(repo, svc); err != nil {
		return err
	}
	svc.AddDomainWorkerStarters(canvasRuntime.StartWorkers)
	if err := prepareStep14ModelDomain(repo, svc); err != nil {
		return err
	}
	if err := prepareStep13Domains(repo, svc, dataDir); err != nil {
		return err
	}
	if err := prepareStep14ChannelDomain(repo, svc); err != nil {
		return err
	}
	if err := prepareStep14AdminDomains(repo, svc, dataDir); err != nil {
		return err
	}
	if err := prepareStep15ContentRuntimes(repo, svc, dataDir); err != nil {
		return err
	}
	return prepareTaskExecutionServices(svc, repo, dataDir)
}

func prepareTaskExecutionServices(svc *Host, repo *repository.Repository, dataDir string) error {
	if err := prepareStep16Execution(repo, svc, dataDir); err != nil {
		return err
	}
	if err := prepareStep16Support(repo, svc, dataDir); err != nil {
		return err
	}
	taskRuntime, err := newTaskRuntime(svc, repo, time.Now)
	if err != nil {
		return err
	}
	svc.SetTaskWorkerDelivery(taskRuntime)
	svc.SetTaskControl(taskRuntime.Control)
	svc.TaskCenter = taskRuntime.Center
	execution, err := step16Execution(svc)
	if err != nil {
		return err
	}
	if err := prepareStep16TaskRuntime(step16TaskBootstrapOptions{Repository: repo, Service: svc, Generation: func() *step16GenerationRuntime { return execution }, AgentOperation: svc.AgentTaskModelOperation, AgentTimeoutMessage: svc.AgentTaskTimeoutMessage()}); err != nil {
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
	if svc.prepared {
		return nil
	}
	if err := prepareTaskServices(svc, repo, dataDir); err != nil {
		return err
	}
	svc.prepared = true
	return nil
}
func (s *Host) RuntimePolicyReader() *platform.Service { return s.Platform() }

const (
	defaultCloudAgentContextWindowTokens = agentruntime.DefaultContextWindowTokens
	defaultCloudAgentMaxOutputTokens     = agentruntime.DefaultMaxOutputTokens
)

type cloudAgentContextBudget = agentruntime.ContextBudget

var defaultCloudAgentContextBudget = agentruntime.DefaultBudget
var cloudAgentContextBudgetFor = agentruntime.BudgetFor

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

func cloudAgentRouteIntersectionBudget(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), stepOutput ...int) (cloudAgentContextBudget, bool) {
	return agentruntime.LogicalRouteIntersectionBudget(cloudAgentRouteFacts(routes), cloudAgentRouteCapacityResolver(routes, normalize), stepOutput...)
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

func (state *cloudAgentRuntime) readBudget() cloudAgentReadBudget {
	return state.callLimits().ReadBudget(state.ReadToolCalls)
}
func cloudAgentCallLimitsForPolicy(policy platform.RuntimeTaskPolicy) cloudAgentCallLimits {
	return cloudAgentCallLimits{
		ToolCallsPerStep:     policy.AgentMaxToolCallsPerStep,
		ReadCallsPerRun:      policy.AgentMaxReadToolCallsPerRun,
		StepsPerRun:          policy.AgentMaxStepsPerRun,
		MutationCallsPerStep: 1,
	}
}
func (state *cloudAgentRuntime) callLimits() cloudAgentCallLimits {
	if state == nil {
		return (cloudAgentCallLimits{}).WithDefaults()
	}
	return state.CallLimits.WithDefaults()
}
func (state *cloudAgentRuntime) callLimitFacts() map[string]any {
	limits := state.callLimits()
	limits.StepsPerRun = limits.StepLimit(state.Request.Budget.MaxSteps)
	return cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentRuntimeCallLimits, CallLimits: &limits, ReadToolCalls: state.ReadToolCalls,
	})
}
