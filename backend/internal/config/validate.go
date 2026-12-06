package config

import (
	"net/url"
	"regexp"
	"strings"
)

var workerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func (d Deployment) Validate() error {
	if strings.TrimSpace(d.Server.DataDir) == "" {
		return invalid("CANVAS_BACKEND_DATA_DIR", "must not be empty")
	}
	if strings.TrimSpace(d.Server.Addr) == "" {
		return invalid("CANVAS_BACKEND_ADDR", "must not be empty")
	}
	if d.Server.ShutdownTimeout <= 0 {
		return invalid("CANVAS_SHUTDOWN_TIMEOUT", "must be positive")
	}
	if err := validateCORS(d.Server.CORSOrigins); err != nil {
		return err
	}
	driver := strings.ToLower(strings.TrimSpace(d.Database.Driver))
	switch driver {
	case "sqlite":
	case "postgres":
		if strings.TrimSpace(d.Database.DSN.Reveal()) == "" {
			return invalid("DATABASE_URL", "must be set when CANVAS_DATABASE_DRIVER=postgres")
		}
	default:
		return invalid("CANVAS_DATABASE_DRIVER", "must be sqlite or postgres")
	}
	if err := validateAgent(d.Agent); err != nil {
		return err
	}
	if err := validateProvider(d.Provider); err != nil {
		return err
	}
	if err := validateURL("CANVAS_PUBLIC_BASE_URL", d.Media.PublicBaseURL); err != nil {
		return err
	}
	if err := validateURL("CANVAS_WHISPER_BASE_URL", d.Media.WhisperBaseURL); err != nil {
		return err
	}
	if strings.TrimSpace(d.Updater.Token.Reveal()) != "" {
		if strings.TrimSpace(d.Updater.Socket) == "" {
			return invalid("CANVAS_UPDATER_SOCKET", "must be set when CANVAS_UPDATER_TOKEN is set")
		}
		if !strings.HasPrefix(d.Updater.Socket, "/") {
			return invalid("CANVAS_UPDATER_SOCKET", "must be an absolute unix socket path")
		}
	}
	return nil
}

func validateAgent(agent AgentConfig) error {
	token := agent.InternalToken.Reveal()
	if token != strings.TrimSpace(token) {
		return invalid("CANVAS_AGENT_INTERNAL_TOKEN", "must not have leading or trailing whitespace")
	}
	if token != "" && len(token) < MinAgentSecretLength {
		return invalid("CANVAS_AGENT_INTERNAL_TOKEN", "must be empty or at least 32 characters")
	}
	if err := validateAgentWorkerBootstrap(agent); err != nil {
		return err
	}
	if userID := strings.TrimSpace(agent.WorkerUserID); userID != "" {
		if len(userID) > 64 || strings.ContainsAny(userID, " \t\r\n") {
			return invalid("CANVAS_AGENT_WORKER_USER_ID", "must be a backend user ID without whitespace")
		}
	}
	return validateAgentLimits(agent)
}

func validateAgentWorkerBootstrap(agent AgentConfig) error {
	workerID := strings.TrimSpace(agent.WorkerID)
	workerToken := strings.TrimSpace(agent.WorkerToken.Reveal())
	switch {
	case workerID == "" && workerToken == "":
	case workerID == "" || workerToken == "":
		return invalid("CANVAS_AGENT_WORKER_ID", "worker ID and token must be configured together")
	case !workerIDPattern.MatchString(workerID):
		return invalid("CANVAS_AGENT_WORKER_ID", "must match [A-Za-z0-9][A-Za-z0-9._-]{0,63}")
	case len(workerToken) < MinAgentSecretLength:
		return invalid("CANVAS_AGENT_WORKER_TOKEN", "must be at least 32 characters")
	}
	return nil
}

func validateAgentLimits(agent AgentConfig) error {
	if agent.Concurrency < 1 {
		return invalid("CANVAS_AGENT_CONCURRENCY", "must be positive")
	}
	if agent.MaxSessions < 1 || agent.MaxSessionsPerUser < 1 || agent.MaxSessionsPerCanvas < 1 {
		return invalid("CANVAS_AGENT_MAX_SESSIONS", "session limits must be positive")
	}
	if agent.StepMaxOutputTokens != 0 && (agent.StepMaxOutputTokens < 256 || agent.StepMaxOutputTokens > 131_072) {
		return invalid("CANVAS_AGENT_STEP_MAX_OUTPUT_TOKENS", "must be 0 or between 256 and 131072")
	}
	if agent.StepTimeoutSeconds != 0 && (agent.StepTimeoutSeconds < 30 || agent.StepTimeoutSeconds > 3_600) {
		return invalid("CANVAS_AGENT_STEP_TIMEOUT_SECONDS", "must be 0 or between 30 and 3600")
	}
	if agent.DirectorPreviewTimeout <= 0 {
		return invalid("CANVAS_AGENT_DIRECTOR_PREVIEW_TIMEOUT", "must be positive")
	}
	return nil
}

func validateProvider(provider ProviderConfig) error {
	if provider.AsyncPollTransientRetries < 0 || provider.AsyncPollTransientRetries > 10 {
		return invalid("CANVAS_ASYNC_POLL_TRANSIENT_RETRIES", "must be between 0 and 10")
	}
	for _, host := range strings.Split(provider.AllowedPrivateUpstreamHost, ",") {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		if strings.Contains(host, "://") || strings.ContainsAny(host, "/?#") {
			return invalid("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "must contain hostnames, not URLs")
		}
	}
	return nil
}

func validateCORS(raw string) error {
	for _, origin := range strings.Split(raw, ",") {
		origin = strings.TrimSpace(origin)
		if origin == "" || origin == "*" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return &ValidationError{Key: "CANVAS_CORS_ORIGINS", Reason: "contains an invalid origin", Cause: err}
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return invalid("CANVAS_CORS_ORIGINS", "origins must use http or https")
		}
	}
	return nil
}

func validateURL(key, raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return &ValidationError{Key: key, Reason: "must be an absolute URL", Cause: err}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return invalid(key, "must use http or https")
	}
	return nil
}
