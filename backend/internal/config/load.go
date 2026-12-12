package config

import (
	"os"
	"strings"
	"time"
)

func FromOS() (Deployment, error) {
	return Load(os.Getenv)
}

func Load(getenv func(string) string) (Deployment, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	deployment := Deployment{
		Server: ServerConfig{
			DataDir:         stringOr(getenv, "CANVAS_BACKEND_DATA_DIR", "data"),
			Addr:            stringOr(getenv, "CANVAS_BACKEND_ADDR", ":8080"),
			AutoMigrate:     true,
			ShutdownTimeout: 10 * time.Minute,
			CORSOrigins:     getenv("CANVAS_CORS_ORIGINS"),
		},
		Database: DatabaseConfig{
			Driver: stringOr(getenv, "CANVAS_DATABASE_DRIVER", "sqlite"),
			DSN:    Secret(getenv("DATABASE_URL")),
		},
		Agent: AgentConfig{
			InternalToken:          Secret(getenv("CANVAS_AGENT_INTERNAL_TOKEN")),
			WorkerID:               strings.TrimSpace(getenv("CANVAS_AGENT_WORKER_ID")),
			WorkerToken:            Secret(getenv("CANVAS_AGENT_WORKER_TOKEN")),
			WorkerUserID:           strings.TrimSpace(getenv("CANVAS_AGENT_WORKER_USER_ID")),
			Concurrency:            4,
			MaxSessions:            64,
			MaxSessionsPerUser:     32,
			MaxSessionsPerCanvas:   16,
			HarnessDir:             strings.TrimSpace(getenv("CANVAS_AGENT_HARNESS_DIR")),
			StepMaxOutputTokens:    16_384,
			StepTimeoutSeconds:     0,
			DirectorPreviewTimeout: 120 * time.Second,
			SDKBusinessDisabled:    false,
		},
		Provider: ProviderConfig{
			PluginsEnabled:             false,
			CatalogDisabled:            false,
			OfficialPluginDir:          strings.TrimSpace(getenv("CANVAS_OFFICIAL_PLUGIN_DIR")),
			AsyncPollTransientRetries:  0,
			AllowPrivateUpstreams:      false,
			AllowedPrivateUpstreamHost: strings.TrimSpace(getenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS")),
		},
		Media: MediaConfig{
			PublicBaseURL:  strings.TrimSpace(getenv("CANVAS_PUBLIC_BASE_URL")),
			WhisperBaseURL: strings.TrimSpace(getenv("CANVAS_WHISPER_BASE_URL")),
			FFmpegPath:     strings.TrimSpace(getenv("CANVAS_FFMPEG_PATH")),
		},
		Updater: UpdaterConfig{
			Token:     Secret(getenv("CANVAS_UPDATER_TOKEN")),
			Socket:    stringOr(getenv, "CANVAS_UPDATER_SOCKET", "/run/open-ai-canvas-updater/updater.sock"),
			SocketDir: stringOr(getenv, "CANVAS_UPDATER_SOCKET_DIR", "/run/open-ai-canvas-updater"),
		},
	}
	var err error
	if deployment.Server.AutoMigrate, err = boolOr(getenv, "CANVAS_AUTO_MIGRATE", true); err != nil {
		return Deployment{}, err
	}
	if deployment.Server.ShutdownTimeout, err = durationOr(getenv, "CANVAS_SHUTDOWN_TIMEOUT", 10*time.Minute); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.Concurrency, err = intOr(getenv, "CANVAS_AGENT_CONCURRENCY", 4, 1, 999); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.MaxSessions, err = intOr(getenv, "CANVAS_AGENT_MAX_SESSIONS", 64, 1, 999); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.MaxSessionsPerUser, err = intOr(getenv, "CANVAS_AGENT_MAX_SESSIONS_PER_USER", 32, 1, 999); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.MaxSessionsPerCanvas, err = intOr(getenv, "CANVAS_AGENT_MAX_SESSIONS_PER_CANVAS", 16, 1, 999); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.StepMaxOutputTokens, err = intOr(getenv, "CANVAS_AGENT_STEP_MAX_OUTPUT_TOKENS", 16_384, 0, 131_072); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.StepTimeoutSeconds, err = intOr(getenv, "CANVAS_AGENT_STEP_TIMEOUT_SECONDS", 0, 0, 3_600); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.DirectorPreviewTimeout, err = durationOr(getenv, "CANVAS_AGENT_DIRECTOR_PREVIEW_TIMEOUT", 120*time.Second); err != nil {
		return Deployment{}, err
	}
	if deployment.Agent.SDKBusinessDisabled, err = boolOr(getenv, "CANVAS_AGENT_SDK_BUSINESS_DISABLED", false); err != nil {
		return Deployment{}, err
	}
	if deployment.Provider.PluginsEnabled, err = boolOr(getenv, "ENABLE_PROVIDER_PLUGINS", false); err != nil {
		return Deployment{}, err
	}
	if deployment.Provider.CatalogDisabled, err = boolOr(getenv, "CANVAS_PROVIDER_CATALOG_DISABLED", false); err != nil {
		return Deployment{}, err
	}
	if deployment.Provider.AsyncPollTransientRetries, err = intOr(getenv, "CANVAS_ASYNC_POLL_TRANSIENT_RETRIES", 0, 0, 10); err != nil {
		return Deployment{}, err
	}
	if deployment.Provider.AllowPrivateUpstreams, err = boolOr(getenv, "CANVAS_ALLOW_PRIVATE_UPSTREAMS", false); err != nil {
		return Deployment{}, err
	}
	if err := deployment.Validate(); err != nil {
		return Deployment{}, err
	}
	return deployment, nil
}

func stringOr(getenv func(string) string, key, fallback string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return fallback
}

func boolOr(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := getenv(key)
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	return ParseBool(key, raw)
}

func durationOr(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := getenv(key)
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	parsed, err := ParseDuration(key, raw)
	if err != nil {
		return 0, err
	}
	if parsed == 0 {
		return 0, invalid(key, "duration must be positive")
	}
	return parsed, nil
}

func intOr(getenv func(string) string, key string, fallback, minValue, maxValue int) (int, error) {
	raw := getenv(key)
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	return parseInt(key, raw, minValue, maxValue)
}
