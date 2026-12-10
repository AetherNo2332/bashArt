package bootstrap

import (
	"errors"
	"fmt"
	"log/slog"
	"time"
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
