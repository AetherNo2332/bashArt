package assembly

import (
	"context"
	"net/http"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
)

func TestAgentWorkerWiringConfigFromEnv_ClockSkew(t *testing.T) {
	base := map[string]string{
		"BASHART_AGENT_WORKER_URL":     "http://127.0.0.1:4310",
		"BASHART_AGENT_PLATFORM_TOKEN": "service-token",
		"BASHART_AGENT_DELEGATION_KEY": "delegation-key",
		"BASHART_AGENT_APPROVAL_KEY":   "approval-key",
	}
	lookup := func(overrides map[string]string) func(string) string {
		return func(key string) string {
			if value, ok := overrides[key]; ok {
				return value
			}
			return base[key]
		}
	}

	cfg, err := AgentWorkerWiringConfigFromEnv(lookup(nil))
	if err != nil {
		t.Fatalf("AgentWorkerWiringConfigFromEnv(defaults): %v", err)
	}
	if agentgateway.DefaultClockSkew != 5*time.Second || cfg.ClockSkew != agentgateway.DefaultClockSkew {
		t.Fatalf("unset clock skew = %s, want default 5s", cfg.ClockSkew)
	}
	if cfg.DelegationTTL != agentgateway.DefaultDelegationTTL || cfg.ApprovalTTL != agentgateway.DefaultApprovalTTL ||
		cfg.ControlLeaseTTL != 120*time.Second {
		t.Fatalf("unset TTL defaults = lease %s, delegation %s, approval %s", cfg.ControlLeaseTTL, cfg.DelegationTTL, cfg.ApprovalTTL)
	}

	for _, tc := range []struct {
		name string
		raw  string
		want time.Duration
	}{
		{"explicit_zero", "0", 0},
		{"explicit_zero_trimmed", " 0 ", 0},
		{"milliseconds", "1500", 1500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := AgentWorkerWiringConfigFromEnv(lookup(map[string]string{"BASHART_AGENT_CLOCK_SKEW_MS": tc.raw}))
			if err != nil {
				t.Fatalf("AgentWorkerWiringConfigFromEnv(%s): %v", tc.name, err)
			}
			if cfg.ClockSkew != tc.want {
				t.Fatalf("clock skew = %s, want %s", cfg.ClockSkew, tc.want)
			}
		})
	}

	for _, raw := range []string{"-1", "-0", "+1", "1.5", "1e3", "fast", "999999999999999999999"} {
		raw := raw
		t.Run("invalid_"+raw, func(t *testing.T) {
			if _, err := AgentWorkerWiringConfigFromEnv(lookup(map[string]string{"BASHART_AGENT_CLOCK_SKEW_MS": raw})); err == nil {
				t.Fatalf("AgentWorkerWiringConfigFromEnv accepted clock skew %q", raw)
			}
		})
	}
	if _, err := AgentWorkerWiringConfigFromEnv(nil); err == nil {
		t.Fatal("AgentWorkerWiringConfigFromEnv(nil) returned nil error")
	}
}

func TestAgentWorkerPlatform_ExplicitZeroClockSkew(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	if env.handler.skew != 5*time.Second {
		t.Fatalf("test helper default platform skew = %s, want 5s", env.handler.skew)
	}
	handler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken:  agentWorkerTestServiceToken,
		DelegationKey: agentWorkerTestDelegationKey,
		ApprovalKey:   agentWorkerTestApprovalKey,
		Now:           func() time.Time { return *env.clock },
		ClockSkew:     0,
		Catalog:       env.catalog,
		Models:        env.models,
		Owners:        env.owners,
		Journal:       env.journal,
		VerifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewAgentWorkerPlatform with explicit zero skew: %v", err)
	}
	if handler.skew != 0 {
		t.Fatalf("explicit zero platform skew = %s, want 0", handler.skew)
	}
	mux := http.NewServeMux()
	handler.Register(mux)
	env.handler, env.mux = handler, mux

	token, err := agentgateway.SignDelegation([]byte(agentWorkerTestDelegationKey), agentgateway.DelegationClaims{
		Sub: agentWorkerTestOwner, Iat: env.clock.Add(-2 * time.Second).Unix(), Exp: env.clock.Add(-time.Second).Unix(),
	})
	if err != nil {
		t.Fatalf("sign expired delegation: %v", err)
	}
	headers := map[string]string{
		"Authorization":                    "Bearer " + agentWorkerTestServiceToken,
		agentgateway.ContractVersionHeader: agentgateway.ContractVersion,
		agentgateway.DelegationHeader:      token,
	}
	rec := env.do(agentgateway.PlatformBasePath+"/profile", headers, map[string]any{
		"owner_user_id": agentWorkerTestOwner,
		"scope":         map[string]any{"type": "asset", "id": "asset-1"},
	})
	requireAgentWorkerError(t, rec, http.StatusUnauthorized, "unauthorized")

	if _, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken: "svc", DelegationKey: "del", ApprovalKey: "app", ClockSkew: -time.Millisecond,
		Catalog: env.catalog, Models: env.models, Owners: env.owners, Journal: env.journal,
		VerifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error { return nil },
	}); err == nil {
		t.Fatal("NewAgentWorkerPlatform accepted a negative clock skew")
	}
}

func TestAgentWorkerExecutionHandler_ExplicitZeroClockSkew(t *testing.T) {
	env := newExecTestEnv(t)
	handler, err := newAgentWorkerExecutionHandler(agentWorkerExecutionPorts{
		platformToken: execTestServiceToken,
		delegationKey: execTestDelegationKey,
		leaseTTL:      execTestLeaseTTL,
		clockSkew:     0,
		now:           func() time.Time { return env.now },
		identity:      env.identity,
		tasks:         env.tasks,
		modelSteps:    env.steps,
	})
	if err != nil {
		t.Fatalf("newAgentWorkerExecutionHandler with explicit zero skew: %v", err)
	}
	if handler.clockSkew != 0 {
		t.Fatalf("explicit zero execution skew = %s, want 0", handler.clockSkew)
	}
	mux := http.NewServeMux()
	if err := handler.Register(mux); err != nil {
		t.Fatalf("Register: %v", err)
	}
	env.handler, env.mux = handler, mux

	token, err := agentgateway.SignDelegation([]byte(execTestDelegationKey), agentgateway.DelegationClaims{
		Sub: execTestOwner, Iat: env.now.Add(-2 * time.Second).Unix(), Exp: env.now.Add(-time.Second).Unix(),
	})
	if err != nil {
		t.Fatalf("sign expired delegation: %v", err)
	}
	headers := env.serviceHeaders()
	headers[agentgateway.DelegationHeader] = token
	rec := env.post(agentWorkerExecutionPathClaim, headers, execClaimBody())
	execRequireError(t, rec, http.StatusUnauthorized, "unauthorized", false)

	if _, err := newAgentWorkerExecutionHandler(agentWorkerExecutionPorts{
		platformToken: execTestServiceToken,
		delegationKey: execTestDelegationKey,
		clockSkew:     -time.Millisecond,
		identity:      env.identity,
		tasks:         env.tasks,
		modelSteps:    env.steps,
	}); err == nil {
		t.Fatal("newAgentWorkerExecutionHandler accepted a negative clock skew")
	}
}
