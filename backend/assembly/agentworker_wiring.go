package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/agentgateway"
	agentgatewayapi "bashart/backend/capability/agentgateway/api"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/skills"
	taskapi "bashart/backend/capability/task/api"
)

// AgentWorkerWiringConfig is the composition-root configuration for the R02b
// Node-worked Agent path. The same service token, delegation key and approval
// key are shared with the Node worker through the deployment environment;
// they are never logged or returned. AgentWorkerWiringConfigFromEnv applies
// the defaults; ClockSkew is passed through as parsed, so explicit zero is
// honored by every mounted handler.
type AgentWorkerWiringConfig struct {
	NodeBaseURL         string
	PlatformToken       string
	DelegationKey       string
	ApprovalKey         string
	ControlLeaseTTL     time.Duration
	ClockSkew           time.Duration
	DelegationTTL       time.Duration
	ApprovalTTL         time.Duration
	MaxSteps            int
	MaxTokensPerStep    int
	MaxCostMicrocredits int64
	ContextWindow       int
	DefinitionID        string
	DefinitionVersion   int
	Now                 func() time.Time
}

// AgentWorkerWiringConfigFromEnv parses the frozen B02 environment contract.
// Errors name only the offending variable, never its value.
func AgentWorkerWiringConfigFromEnv(lookup func(string) string) (AgentWorkerWiringConfig, error) {
	if lookup == nil {
		return AgentWorkerWiringConfig{}, errors.New("assembly: agent worker wiring config requires an env lookup")
	}
	required := func(name string) (string, error) {
		value := strings.TrimSpace(lookup(name))
		if value == "" {
			return "", fmt.Errorf("assembly: %s is required", name)
		}
		return value, nil
	}
	cfg := AgentWorkerWiringConfig{
		ControlLeaseTTL:     120 * time.Second,
		ClockSkew:           agentgateway.DefaultClockSkew,
		DelegationTTL:       agentgateway.DefaultDelegationTTL,
		ApprovalTTL:         agentgateway.DefaultApprovalTTL,
		MaxSteps:            12,
		MaxTokensPerStep:    16_384,
		MaxCostMicrocredits: 50000,
		ContextWindow:       131072,
		DefinitionID:        agentWorkerDefaultDefinitionID,
		DefinitionVersion:   agentWorkerDefaultDefinitionVersion,
		Now:                 time.Now,
	}
	var err error
	if cfg.NodeBaseURL, err = required("BASHART_AGENT_WORKER_URL"); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.PlatformToken, err = required("BASHART_AGENT_PLATFORM_TOKEN"); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.DelegationKey, err = required("BASHART_AGENT_DELEGATION_KEY"); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.ApprovalKey, err = required("BASHART_AGENT_APPROVAL_KEY"); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	seconds := func(name string, def time.Duration) (time.Duration, error) {
		raw := strings.TrimSpace(lookup(name))
		if raw == "" {
			return def, nil
		}
		value, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || value <= 0 {
			return 0, fmt.Errorf("assembly: %s must be a positive integer", name)
		}
		return time.Duration(value) * time.Second, nil
	}
	if cfg.ControlLeaseTTL, err = seconds("BASHART_AGENT_CONTROL_LEASE_TTL_SECONDS", cfg.ControlLeaseTTL); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.DelegationTTL, err = seconds("BASHART_AGENT_DELEGATION_TTL_SECONDS", cfg.DelegationTTL); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.ApprovalTTL, err = seconds("BASHART_AGENT_APPROVAL_TTL_SECONDS", cfg.ApprovalTTL); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	if cfg.ClockSkew, err = parseAgentWorkerClockSkewEnv(lookup); err != nil {
		return AgentWorkerWiringConfig{}, err
	}
	return cfg, nil
}

// AgentWorkerRuntime is the mounted Node-worker edge. It has no Go Agent
// scheduler, loop, store or maintenance goroutine: the Node worker owns all
// Agent execution through the private management listener and calls back into
// the Go platform ports for Task/Billing/model/tools/context authority.
type AgentWorkerRuntime struct {
	Gateway    http.Handler
	Execution  *AgentWorkerExecutionHandler
	Platform   *AgentWorkerPlatform
	OwnerCheck http.Handler
}

// AttachAgentWorker builds and mounts the Node-worked Agent edge on the
// platform router. The Node worker is the only Agent writer; no Agent table is
// read or written by this wiring.
func AttachAgentWorker(p *Platform, deps PlatformDeps, cfg AgentWorkerWiringConfig) (*AgentWorkerRuntime, error) {
	if p == nil || p.Workbench == nil || p.Workbench.Task == nil || p.Workbench.Slice1 == nil ||
		p.Workbench.Slice1.Identity == nil || p.Workbench.LogicalModel == nil || p.Routes == nil {
		return nil, errors.New("assembly: AttachAgentWorker requires platform DB/Task/Identity/model/router graph")
	}
	sd := deps.Workbench.Slice1
	if sd.DB == nil {
		return nil, errors.New("assembly: AttachAgentWorker requires the platform database")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ControlLeaseTTL <= 0 {
		cfg.ControlLeaseTTL = 120 * time.Second
	}
	if cfg.DelegationTTL <= 0 {
		cfg.DelegationTTL = agentgateway.DefaultDelegationTTL
	}
	if cfg.ApprovalTTL <= 0 {
		cfg.ApprovalTTL = agentgateway.DefaultApprovalTTL
	}
	if cfg.MaxSteps <= 0 || cfg.MaxTokensPerStep <= 0 || cfg.MaxCostMicrocredits <= 0 || cfg.ContextWindow <= 0 {
		return nil, errors.New("assembly: AttachAgentWorker requires positive agent limits")
	}
	if strings.TrimSpace(cfg.DefinitionID) == "" || cfg.DefinitionVersion <= 0 {
		return nil, errors.New("assembly: AttachAgentWorker requires a definition id and positive version")
	}
	if strings.TrimSpace(cfg.NodeBaseURL) == "" || strings.TrimSpace(cfg.PlatformToken) == "" ||
		strings.TrimSpace(cfg.DelegationKey) == "" || strings.TrimSpace(cfg.ApprovalKey) == "" {
		return nil, errors.New("assembly: AttachAgentWorker requires Node URL, platform token, delegation key and approval key")
	}

	gatewayModule, err := agentgateway.New(agentgatewayapi.Deps{
		Config: agentgatewayapi.Config{
			NodeBaseURL:   cfg.NodeBaseURL,
			PlatformToken: cfg.PlatformToken,
			DelegationKey: []byte(cfg.DelegationKey),
			ApprovalKey:   []byte(cfg.ApprovalKey),
			DelegationTTL: cfg.DelegationTTL,
			ApprovalTTL:   cfg.ApprovalTTL,
			ClockSkew:     cfg.ClockSkew,
			ClockSkewSet:  true,
		},
		Now:           cfg.Now,
		OwnerIdentity: p.Workbench.Slice1.Identity,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent worker gateway: %w", err)
	}
	gateway, err := agentgatewayhttp.New(agentgatewayhttp.Deps{
		Module: gatewayModule,
		ResolveRequest: func(r *http.Request) (identityapi.Principal, error) {
			return resolveRequestPrincipal(p.Workbench.Slice1.Identity, r)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent worker gateway surface: %w", err)
	}

	execution, err := NewAgentWorkerExecutionHandler(AgentWorkerExecutionDeps{
		Workbench: p.Workbench,
		Catalog:   p.AgentToolCatalog(),
		Config: AgentWorkerExecutionConfig{
			PlatformToken:   cfg.PlatformToken,
			DelegationKey:   cfg.DelegationKey,
			ControlLeaseTTL: cfg.ControlLeaseTTL,
			ClockSkew:       cfg.ClockSkew,
			Now:             cfg.Now,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent worker execution: %w", err)
	}

	journal, err := NewAgentWorkerOperationJournal(sd.DB, sd.SQLDialect, cfg.Now)
	if err != nil {
		return nil, fmt.Errorf("assembly: agent platform operation journal: %w", err)
	}
	verifyControl := newAgentWorkerVerifyControl(p)
	var _ AgentWorkerSkillResolver = (*skills.Module)(nil)
	platformHandler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken:     cfg.PlatformToken,
		DelegationKey:    cfg.DelegationKey,
		ApprovalKey:      cfg.ApprovalKey,
		Now:              cfg.Now,
		ClockSkew:        cfg.ClockSkew,
		Catalog:          p.AgentToolCatalog(),
		Models:           p.Workbench.LogicalModel,
		Owners:           p.Workbench.Slice1.Identity,
		Skills:           p.Workbench.Slice1.Skills,
		ContextProviders: p.AgentContextProviders(),
		Journal:          journal,
		VerifyControl:    verifyControl,
		Limits: AgentWorkerLimits{
			MaxSteps:            cfg.MaxSteps,
			MaxTokensPerStep:    cfg.MaxTokensPerStep,
			MaxCostMicrocredits: cfg.MaxCostMicrocredits,
			ContextWindow:       cfg.ContextWindow,
			MaxToolCallsPerStep: agentgatewayapi.DefaultMaxToolCallsPerStep,
			MaxQueuePerSession:  agentgatewayapi.DefaultMaxQueuePerSession,
			MaxQueuePerUser:     agentgatewayapi.DefaultMaxQueuePerUser,
		},
		Policy: func(ctx context.Context) agentgatewayapi.AgentPolicy {
			if p.Workbench.Slice1.Policy == nil {
				return agentgatewayapi.AgentPolicy{}
			}
			setting, ok, err := p.Workbench.Slice1.Policy.Get(ctx, agentgatewayapi.KeyAgentPolicy)
			if err != nil || !ok || len(setting.Value) == 0 {
				return agentgatewayapi.AgentPolicy{}
			}
			var doc agentgatewayapi.AgentPolicy
			if err := json.Unmarshal(setting.Value, &doc); err != nil {
				return agentgatewayapi.AgentPolicy{}
			}
			return doc
		},
		DefinitionID:      cfg.DefinitionID,
		DefinitionVersion: cfg.DefinitionVersion,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent platform: %w", err)
	}

	p.Routes.Handle("/agent/", gateway)
	ownerCheck := gateway.OwnerCheckHandler()
	p.Routes.Handle(agentgateway.OwnerCheckPath, ownerCheck)
	if err := execution.Register(p.Routes); err != nil {
		return nil, fmt.Errorf("assembly: register agent worker execution: %w", err)
	}
	platformHandler.Register(p.Routes)
	p.Routes.Handle(agentWorkerInflightPath, newAgentWorkerInFlightHandler(p, cfg))

	return &AgentWorkerRuntime{Gateway: gateway, Execution: execution, Platform: platformHandler, OwnerCheck: ownerCheck}, nil
}

// newAgentWorkerVerifyControl re-checks the current fenced control Task lease
// and the live owner/target binding on every tool invocation. It never trusts
// the Node-supplied control triple on its own.
func newAgentWorkerVerifyControl(p *Platform) AgentWorkerVerifyControl {
	return func(ctx context.Context, ownerUserID, runID string, scope agentWorkerScopeRef, control AgentWorkerControlRef) error {
		if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(runID) == "" ||
			!agentWorkerExecutionValidID(control.WorkerID) || !agentWorkerExecutionValidID(control.LeaseID) || control.Fence <= 0 {
			return agentWorkerExecutionLeaseLostError("control lease is no longer valid")
		}
		lease, err := p.Workbench.Task.FenceClaimed(ctx, control.LeaseID, control.WorkerID)
		if err != nil {
			return agentWorkerExecutionLeaseError(err)
		}
		if lease.Epoch != control.Fence || !agentWorkerExecutionControlLeaseValid(lease, control.WorkerID, ownerUserID) {
			return agentWorkerExecutionLeaseLostError("control lease is no longer valid")
		}
		if lease.CancelRequested {
			return agentWorkerExecutionLeaseLostError("control lease has been canceled")
		}
		principal, err := p.Workbench.Slice1.Identity.TaskPrincipal(ctx, ownerUserID)
		if err != nil {
			if errors.Is(err, identityapi.ErrUnavailable) {
				return agentWorkerExecutionUnavailableError("owner identity check is unavailable")
			}
			return agentWorkerExecutionOwnerInactiveError()
		}
		if principal.UserID != ownerUserID || principal.Status != "active" {
			return agentWorkerExecutionOwnerInactiveError()
		}
		snapshot, err := p.Workbench.Task.Snapshot(ctx, taskPrincipalFromIdentity(principal), control.LeaseID)
		if err != nil {
			return agentWorkerExecutionLeaseError(err)
		}
		if !agentWorkerExecutionControlSnapshotValid(snapshot, ownerUserID, runID) || !agentWorkerControlScopeMatchesInput(snapshot.InputJSON, snapshot.BusinessRef, scope) {
			return agentWorkerExecutionLeaseLostError("control lease is no longer valid")
		}
		if err := p.Workbench.Slice1.Identity.Authorize(ctx, principal, identityapi.AccessRequest{
			Kind: agentWorkerExecutionControlTargetKind, Capability: identityapi.Capability("write"), Owners: []string{ownerUserID},
		}); err != nil {
			if errors.Is(err, identityapi.ErrUnavailable) {
				return agentWorkerExecutionUnavailableError("owner target authorization is unavailable")
			}
			return agentWorkerExecutionForbiddenError("owner or target is not authorized for the agent control lease")
		}
		return nil
	}
}

const agentWorkerInflightPath = agentgateway.PlatformBasePath + "/control/inflight"

// agentTaskInFlight is the narrow Task read used for E3 cleanup occupancy.
type agentTaskInFlight interface {
	InFlight(ctx context.Context, principal taskapi.Principal, target taskapi.Target) ([]taskapi.TaskSnapshot, error)
}

// agentTaskRunOccupancy adapts the public owner-scoped Task read. The owner is
// the durable Agent run owner and is only used as a read subject, so cleanup
// still works after an account is disabled.
type agentTaskRunOccupancy struct{ tasks agentTaskInFlight }

func (o agentTaskRunOccupancy) InFlightForRun(ctx context.Context, userID, runID string) (bool, error) {
	if o.tasks == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(runID) == "" {
		return false, errors.New("assembly: agent run occupancy requires the task module, an owner and a run")
	}
	snapshots, err := o.tasks.InFlight(ctx, taskapi.Principal{UserID: userID, OwnerKind: "user"},
		taskapi.Target{Kind: "agent", ID: userID})
	if err != nil {
		return false, err
	}
	for _, snapshot := range snapshots {
		if snapshot.BusinessRef == runID {
			return true, nil
		}
	}
	return false, nil
}

type agentWorkerInflightRequest struct {
	OwnerUserID string `json:"owner_user_id"`
	RunID       string `json:"run_id"`
}

// newAgentWorkerInFlightHandler serves the E3 Task occupancy read used by
// Node's deleted-session cleanup. It is service-token only (with an optional
// delegation that must name the same owner), reads Task's public DTO surface
// and never writes.
func newAgentWorkerInFlightHandler(p *Platform, cfg AgentWorkerWiringConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusMethodNotAllowed, "invalid", "method not allowed", false))
			return
		}
		claims, perr := agentgatewayhttp.VerifyPlatformAuth(r, cfg.PlatformToken, []byte(cfg.DelegationKey), cfg.Now(), cfg.ClockSkew, true)
		if perr != nil {
			agentgatewayhttp.WritePlatformError(w, perr)
			return
		}
		var req agentWorkerInflightRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, agentWorkerExecutionMaxControlBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "invalid request body", false))
			return
		}
		req.OwnerUserID = strings.TrimSpace(req.OwnerUserID)
		req.RunID = strings.TrimSpace(req.RunID)
		if req.OwnerUserID == "" || req.RunID == "" {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id and run_id are required", false))
			return
		}
		if claims.Sub != "" && claims.Sub != req.OwnerUserID {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "forbidden", "owner does not match the delegated subject", false))
			return
		}
		inFlight, err := (agentTaskRunOccupancy{tasks: p.Workbench.Task}).InFlightForRun(r.Context(), req.OwnerUserID, req.RunID)
		if err != nil {
			agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionUnavailableError("task in-flight read is unavailable"))
			return
		}
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, map[string]any{"in_flight": inFlight})
	})
}
