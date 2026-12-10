package config

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestParseBoolAcceptsSupportedSpellings(t *testing.T) {
	for _, raw := range []string{"1", "true", "TRUE", "yes", "on"} {
		value, err := ParseBool("TEST_BOOL", raw)
		if err != nil || !value {
			t.Fatalf("ParseBool(%q) = %v, %v", raw, value, err)
		}
	}
	for _, raw := range []string{"0", "false", "no", "off"} {
		value, err := ParseBool("TEST_BOOL", raw)
		if err != nil || value {
			t.Fatalf("ParseBool(%q) = %v, %v", raw, value, err)
		}
	}
	if _, err := ParseBool("TEST_BOOL", "maybe"); err == nil {
		t.Fatal("invalid bool accepted")
	}
}

func TestLoadDefaultsAndOverrides(t *testing.T) {
	env := map[string]string{
		"CANVAS_BACKEND_DATA_DIR":             "C:/data",
		"CANVAS_BACKEND_ADDR":                 ":9090",
		"CANVAS_AUTO_MIGRATE":                 "no",
		"CANVAS_SHUTDOWN_TIMEOUT":             "45s",
		"CANVAS_AGENT_INTERNAL_TOKEN":         strings.Repeat("i", 32),
		"CANVAS_AGENT_WORKER_ID":              "worker-1",
		"CANVAS_AGENT_WORKER_TOKEN":           strings.Repeat("w", 32),
		"ENABLE_PROVIDER_PLUGINS":             "on",
		"CANVAS_ASYNC_POLL_TRANSIENT_RETRIES": "3",
	}
	deployment, err := Load(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if deployment.Server.DataDir != "C:/data" || deployment.Server.Addr != ":9090" {
		t.Fatalf("server config = %+v", deployment.Server)
	}
	if deployment.Server.AutoMigrate || deployment.Server.ShutdownTimeout != 45*time.Second {
		t.Fatalf("server flags = %+v", deployment.Server)
	}
	if !deployment.Provider.PluginsEnabled || deployment.Provider.AsyncPollTransientRetries != 3 {
		t.Fatalf("provider config = %+v", deployment.Provider)
	}
	if !deployment.AgentCapability().Enabled {
		t.Fatal("agent should be enabled")
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"bad bool":       {"CANVAS_AUTO_MIGRATE": "maybe"},
		"bad duration":   {"CANVAS_SHUTDOWN_TIMEOUT": "soon"},
		"zero duration":  {"CANVAS_SHUTDOWN_TIMEOUT": "0s"},
		"negative retry": {"CANVAS_ASYNC_POLL_TRANSIENT_RETRIES": "-1"},
		"bad driver":     {"CANVAS_DATABASE_DRIVER": "mysql"},
		"postgres dsn":   {"CANVAS_DATABASE_DRIVER": "postgres"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(func(key string) string { return env[key] }); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

func TestAgentTokenAndWorkerBootstrapConsistency(t *testing.T) {
	cases := []struct {
		name       string
		env        map[string]string
		wantErr    bool
		wantEnable bool
		wantReason string
	}{
		{name: "missing", env: map[string]string{}, wantReason: AgentReasonTokenMissing},
		{name: "short", env: map[string]string{"CANVAS_AGENT_INTERNAL_TOKEN": strings.Repeat("x", 31)}, wantErr: true},
		{name: "whitespace", env: map[string]string{"CANVAS_AGENT_INTERNAL_TOKEN": " " + strings.Repeat("x", 32)}, wantErr: true},
		{name: "valid", env: map[string]string{"CANVAS_AGENT_INTERNAL_TOKEN": strings.Repeat("x", 32)}, wantEnable: true, wantReason: AgentReasonTokenConfigured},
		{name: "worker half", env: map[string]string{
			"CANVAS_AGENT_INTERNAL_TOKEN": strings.Repeat("x", 32),
			"CANVAS_AGENT_WORKER_ID":      "worker",
		}, wantErr: true},
		{name: "worker short", env: map[string]string{
			"CANVAS_AGENT_INTERNAL_TOKEN": strings.Repeat("x", 32),
			"CANVAS_AGENT_WORKER_ID":      "worker",
			"CANVAS_AGENT_WORKER_TOKEN":   strings.Repeat("w", 31),
		}, wantErr: true},
		{name: "worker bad id", env: map[string]string{
			"CANVAS_AGENT_INTERNAL_TOKEN": strings.Repeat("x", 32),
			"CANVAS_AGENT_WORKER_ID":      "bad worker",
			"CANVAS_AGENT_WORKER_TOKEN":   strings.Repeat("w", 32),
		}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deployment, err := Load(func(key string) string { return tc.env[key] })
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected validation error, got %+v", deployment.AgentCapability())
				}
				var validation *ValidationError
				if !errors.As(err, &validation) {
					t.Fatalf("error type = %T", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			capability := deployment.AgentCapability()
			if capability.Enabled != tc.wantEnable || capability.Reason != tc.wantReason {
				t.Fatalf("capability = %+v", capability)
			}
		})
	}
}

func TestSecretDoesNotLeakThroughFormattingOrJSON(t *testing.T) {
	secret := Secret("super-secret-value")
	if strings.Contains(secret.String(), "super-secret") {
		t.Fatal("String leaked secret")
	}
	if strings.Contains(secret.GoString(), "super-secret") {
		t.Fatal("GoString leaked secret")
	}
	if strings.Contains(secret.LogValue().String(), "super-secret") {
		t.Fatal("LogValue leaked secret")
	}
	encoded, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "super-secret") {
		t.Fatalf("JSON leaked secret: %s", encoded)
	}
	if _, ok := any(slog.StringValue(secret.Reveal())).(slog.Value); !ok {
		t.Fatal("unreachable")
	}
}

func TestValidationErrorNeverContainsSecret(t *testing.T) {
	_, err := Load(func(key string) string {
		if key == "CANVAS_AGENT_WORKER_TOKEN" {
			return "too-short"
		}
		return ""
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "too-short") {
		t.Fatalf("error leaked secret: %v", err)
	}
}
