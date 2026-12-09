package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/logging"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/updaterclient"
	"yingce/backend/internal/workbench"

	"github.com/gin-gonic/gin"
)

func main() {
	logConfig, err := logging.ConfigFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	logging.Setup(logConfig)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dataDir := env("CANVAS_BACKEND_DATA_DIR", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	db, err := database.Open(database.Config{
		Driver:  env("CANVAS_DATABASE_DRIVER", "sqlite"),
		DSN:     os.Getenv("DATABASE_URL"),
		DataDir: dataDir,
	})
	if err != nil {
		return err
	}
	if err := database.ConfigurePool(db); err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	autoMigrate, err := envBool("CANVAS_AUTO_MIGRATE", true)
	if err != nil {
		return err
	}
	if autoMigrate {
		err = database.MigrateSchema(db)
	} else {
		err = database.RequireSchemaVersion(db)
	}
	if err != nil {
		return err
	}

	repo := repository.New(db)
	addr := env("CANVAS_BACKEND_ADDR", ":8080")
	svc := newAppService(repo, dataDir)
	repo = svc.HostRepository()
	if updaterToken := strings.TrimSpace(os.Getenv("CANVAS_UPDATER_TOKEN")); updaterToken != "" {
		svc.ConfigureUpdateManager(updaterclient.New(env("CANVAS_UPDATER_SOCKET", "/run/open-ai-canvas-updater/updater.sock"), updaterToken))
	}
	defer svc.Close()
	if err := svc.ValidateRuntime(); err != nil {
		return err
	}
	// Cloud Agent 运行一律 engine=pi，由 agent/ 的独立 Node worker 领取；worker 协议只在
	// CANVAS_AGENT_INTERNAL_TOKEN 存在时挂载（handler.RegisterInternalAgentRoutes）。缺 token
	// 时新运行会一直停在 queued、没有终态，所以这里必须显式可见。
	if strings.TrimSpace(os.Getenv("CANVAS_AGENT_INTERNAL_TOKEN")) == "" {
		log.Printf("CANVAS_AGENT_INTERNAL_TOKEN is empty: /internal-agent is not mounted and Cloud Agent runs stay queued until a Pi worker is configured")
	}
	if err := prepareTaskServices(svc, repo, dataDir); err != nil {
		return err
	}
	domains, err := newCanvasAPIDomains(repo, dataDir, svc)
	if err != nil {
		return err
	}
	defer domains.Close()
	r := gin.New()
	// 访问日志：成功的查询类请求只在 debug 级别输出，避免轮询和列表查询把日志打爆。
	r.Use(logging.AccessLog(redactCanvasSharePath), logging.Recovery())
	r.Use(handler.RequestCorrelationMiddleware())
	corsMiddleware, err := cors()
	if err != nil {
		return err
	}
	handler.ConfigureRuntime(svc.Platform())
	status := newSystemStatus(db, svc)
	r.Use(corsMiddleware, status.drainEventStreams)
	api := r.Group("/api")
	registerSystemStatusRoutes(api, status)
	handler.RegisterOAuthCallbackRoutes(r, domains.ports.Auth.Auth)
	handler.RegisterCanvasAPI(api, domains.ports)
	// Pi worker 桥接挂在 /api 之外，公网 web 代理不转发；仅 Compose 内网的 agent 服务访问。
	handler.RegisterInternalAgentRoutes(r, internalAgentPorts(svc))
	r.NoRoute(handler.SystemProxyNoRouteHandler(domains.ports.SystemProxy, svc.Platform()))

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	workerTimeout, err := envDuration("CANVAS_SHUTDOWN_TIMEOUT", 10*time.Minute)
	if err != nil {
		_ = listener.Close()
		return err
	}
	httpServer := &http.Server{Handler: r, ReadHeaderTimeout: 10 * time.Second}
	svc.StartWorker()
	// 启动后回填存量视频的播放副本转码（幂等，无待处理项即退出）。
	go svc.BackfillPlaybackTranscodes()
	// 启动后为本地存储中尺寸未知的存量视频补探测宽高（有界、幂等；对象存储视频在短剧投送时按需修复）。
	go svc.BackfillVideoResourceDimensions(ctx)
	status.markStarted()
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()
	slog.Info("backend listening", "addr", addr)

	var serveFailure error
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveFailure = fmt.Errorf("HTTP 服务异常退出：%w", err)
		}
	}

	domains.worker.BeginDrain()
	status.beginDrain()
	if err := shutdownHTTPAndWorkers(httpServer, workerTimeout, serveFailure, domains.worker.Stop, svc.StopWorker); err != nil {
		return err
	}
	slog.Info("backend stopped gracefully")
	return nil
}

func ensureBuiltinWorkbenchCatalog(repo *repository.Repository) error {
	return workbench.New(repo, nil, nil).EnsureBuiltinCatalog()
}

func prepareTaskServices(svc *service.Service, repo *repository.Repository, dataDir string) error {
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

// The control plane is installed before core construction, so its worker uses
// the same delivery/grant authority from its first claim onward.
func prepareTaskExecutionServices(svc *service.Service, repo *repository.Repository, dataDir string) error {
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
	handler.ConfigureTaskCenter(taskRuntime.Center)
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

func logLegacyStorageMigration(svc *service.Service) {
	summary, err := svc.MigrateLegacyStorage()
	if err != nil {
		slog.Warn("storage migration skipped after error", "error", err)
		return
	}
	if summary.Backup != "" {
		slog.Info("storage migration completed", "tasks", summary.Tasks, "assets", summary.Assets, "projects", summary.Projects, "backup", summary.Backup)
	}
}

func redactCanvasSharePath(path string) string {
	const prefix = "/api/public/canvas-shares/"
	if !strings.HasPrefix(path, prefix) {
		return path
	}
	remainder := strings.TrimPrefix(path, prefix)
	if index := strings.IndexByte(remainder, '/'); index >= 0 {
		return prefix + ":token" + remainder[index:]
	}
	return prefix + ":token"
}

func env(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func envBool(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s 必须是 true 或 false", key)
	}
	return parsed, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s 必须是正数时长，例如 10m", key)
	}
	return parsed, nil
}

const corsAllowedHeaders = "Accept, Content-Type, Authorization, X-Requested-With, X-Canvas-Scene, X-Idempotency-Key, X-Canvas-Trace-ID, X-Canvas-Upstream-URL, X-Canvas-Upstream-Format, X-Canvas-Upstream-Base-URL"

const corsAllowedMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"

type corsPolicy struct {
	origins  map[string]struct{}
	allowAny bool
}

func cors() (gin.HandlerFunc, error) {
	policy, err := parseCORSPolicy(os.Getenv("CANVAS_CORS_ORIGINS"))
	if err != nil {
		return nil, err
	}
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" && !allowedOriginWithPolicy(c, origin, policy) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "data": nil, "msg": "不允许的跨域来源"})
			return
		}
		if origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers")
		}
		c.Header("Access-Control-Allow-Headers", corsAllowedHeaders)
		c.Header("Access-Control-Expose-Headers", "X-Request-ID, X-Canvas-Trace-ID, X-Diagnostic-Bundle-ID, X-Diagnostic-Schema-Version")
		c.Header("Access-Control-Allow-Methods", corsAllowedMethods)
		c.Header("Access-Control-Max-Age", "86400")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}, nil
}

func allowedOrigin(c *gin.Context, origin string) bool {
	policy, err := parseCORSPolicy(os.Getenv("CANVAS_CORS_ORIGINS"))
	if err != nil {
		return false
	}
	return allowedOriginWithPolicy(c, origin, policy)
}

func parseCORSPolicy(raw string) (corsPolicy, error) {
	policy := corsPolicy{origins: make(map[string]struct{})}
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if value == "*" {
			policy.allowAny = true
			continue
		}
		normalized, err := normalizeCORSOrigin(value)
		if err != nil {
			return corsPolicy{}, fmt.Errorf("CANVAS_CORS_ORIGINS contains invalid origin %q: %w", value, err)
		}
		policy.origins[normalized] = struct{}{}
	}
	return policy, nil
}

func normalizeCORSOrigin(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("origin is empty")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("origin must be an http or https origin")
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("origin must not contain a path, query, or fragment")
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), nil
}

func allowedOriginWithPolicy(c *gin.Context, origin string, policy corsPolicy) bool {
	normalizedOrigin, err := normalizeCORSOrigin(origin)
	if err != nil {
		return false
	}
	parsed, err := url.Parse(normalizedOrigin)
	if err != nil {
		return false
	}
	requestHost := c.Request.Host
	if forwardedHost := strings.TrimSpace(c.GetHeader("X-Forwarded-Host")); forwardedHost != "" {
		requestHost = strings.TrimSpace(strings.Split(forwardedHost, ",")[0])
	}
	if strings.EqualFold(parsed.Host, strings.TrimSpace(requestHost)) {
		return true
	}
	if policy.allowAny {
		return true
	}
	if _, ok := policy.origins[normalizedOrigin]; ok {
		return true
	}
	if len(policy.origins) > 0 {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return (host == "localhost" || host == "127.0.0.1" || host == "::1") && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func initializeBuiltinCatalogs(svc *service.Service, repo *repository.Repository, dataDir string) error {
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
