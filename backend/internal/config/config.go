// Package config owns typed deployment configuration. It is a leaf package:
// only the standard library may be imported here.
package config

import "time"

type Deployment struct {
	Server   ServerConfig
	Database DatabaseConfig
	Agent    AgentConfig
	Provider ProviderConfig
	Media    MediaConfig
	Updater  UpdaterConfig
}

type ServerConfig struct {
	DataDir         string
	Addr            string
	AutoMigrate     bool
	ShutdownTimeout time.Duration
	CORSOrigins     string
}

type DatabaseConfig struct {
	Driver string
	DSN    Secret
}

type AgentConfig struct {
	InternalToken          Secret
	WorkerID               string
	WorkerToken            Secret
	WorkerUserID           string
	Concurrency            int
	MaxSessions            int
	MaxSessionsPerUser     int
	MaxSessionsPerCanvas   int
	HarnessDir             string
	StepMaxOutputTokens    int
	StepTimeoutSeconds     int
	DirectorPreviewTimeout time.Duration
	SDKBusinessDisabled    bool
}

type ProviderConfig struct {
	PluginsEnabled             bool
	CatalogDisabled            bool
	OfficialPluginDir          string
	AsyncPollTransientRetries  int
	AllowPrivateUpstreams      bool
	AllowedPrivateUpstreamHost string
}

type MediaConfig struct {
	PublicBaseURL  string
	WhisperBaseURL string
	FFmpegPath     string
}

type UpdaterConfig struct {
	Token     Secret
	Socket    string
	SocketDir string
}

type Capability struct {
	Enabled bool
	Reason  string
}

type AgentCapability struct {
	Capability
	InternalTokenConfigured bool
	WorkerBootstrap         string
}

const (
	AgentReasonTokenMissing    = "agent_internal_token_missing"
	AgentReasonTokenInvalid    = "agent_internal_token_invalid"
	AgentReasonTokenConfigured = "agent_internal_token_configured"
	AgentWorkerBootstrapAbsent = "absent"
	AgentWorkerBootstrapReady  = "configured"
)

func (d Deployment) AgentCapability() AgentCapability {
	token := d.Agent.InternalToken.Reveal()
	capability := AgentCapability{InternalTokenConfigured: token != ""}
	switch {
	case token == "":
		capability.Reason = AgentReasonTokenMissing
	case len(token) < MinAgentSecretLength:
		capability.Reason = AgentReasonTokenInvalid
	default:
		capability.Enabled = true
		capability.Reason = AgentReasonTokenConfigured
	}
	if d.Agent.WorkerID != "" && d.Agent.WorkerToken.Reveal() != "" {
		capability.WorkerBootstrap = AgentWorkerBootstrapReady
	} else {
		capability.WorkerBootstrap = AgentWorkerBootstrapAbsent
	}
	return capability
}

const MinAgentSecretLength = 32
