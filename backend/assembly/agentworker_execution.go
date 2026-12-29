package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/agentgateway"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/toolcatalog"
)

// This file owns the B02 §3.1 platform execution ports the Node-managed Agent
// worker calls over the private platform API: control lease submit/claim/
// renew/release and the model-step execution port. Task, Billing, Identity,
// Assets and the model-step runner remain the Go authority; the worker presents
// only its service token (plus the user delegation where required), its worker
// id and the fenced Task lease. No old Agent table or old Agent store is read
// or written here.

const (
	agentWorkerExecutionDefaultLeaseTTL    = 120 * time.Second
	agentWorkerExecutionClaimRetryAfterMS  = 1000
	agentWorkerExecutionMaxControlBody     = 64 << 10
	agentWorkerExecutionMaxModelStepBody   = 4 << 20
	agentWorkerExecutionTaskConsumerKind   = "agent"
	agentWorkerExecutionRunCapability      = "agent.run"
	agentWorkerExecutionRunTaskType        = "agent_run"
	agentWorkerExecutionControlTargetKind  = "agent"
	agentWorkerExecutionRunOperationID     = "run"
	agentWorkerExecutionModelStepOperation = "model_step"
)

// Platform paths registered by this handler (B02 §3.1). Other platform
// endpoints (owner/check, profile, tools, context) belong to other files and
// are mounted independently so no handler claims the whole subtree.
const (
	agentWorkerExecutionPathSubmit    = agentgateway.PlatformBasePath + "/control/submit"
	agentWorkerExecutionPathClaim     = agentgateway.PlatformBasePath + "/control/claim"
	agentWorkerExecutionPathRenew     = agentgateway.PlatformBasePath + "/control/renew"
	agentWorkerExecutionPathRelease   = agentgateway.PlatformBasePath + "/control/release"
	agentWorkerExecutionPathModelStep = agentgateway.PlatformBasePath + "/model-step"
)

const (
	agentWorkerExecutionEnvPlatformToken = "BASHART_AGENT_PLATFORM_TOKEN"
	agentWorkerExecutionEnvDelegationKey = "BASHART_AGENT_DELEGATION_KEY"
	agentWorkerExecutionEnvLeaseTTL      = "BASHART_AGENT_CONTROL_LEASE_TTL_SECONDS"
	agentWorkerExecutionEnvClockSkew     = "BASHART_AGENT_CLOCK_SKEW_MS"
)

// agentWorkerModelStepBackend is the narrow model-step port. Production uses
// the real runner returned by NewAgentModelStepRunner; tests inject a fake and
// assert a denied or lost control lease never reaches it.
type agentWorkerModelStepBackend interface {
	ModelStep(ctx context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error)
}

// agentWorkerExecutionIdentity is the narrow Identity port used to re-check the
// owner account and the durable agent target on every execution call. The
// concrete *identity.Module satisfies it.
type agentWorkerExecutionIdentity interface {
	TaskPrincipal(ctx context.Context, userID string) (identityapi.Principal, error)
	Authorize(ctx context.Context, subject identityapi.Principal, request identityapi.AccessRequest) error
}

// agentWorkerExecutionTasks is the narrow Task control-plane port. Every method
// already exists on *task.Module; the handler never opens a task table and
// never invents a lease, fence or idempotency key of its own.
type agentWorkerExecutionTasks interface {
	SubmitControlLease(ctx context.Context, principal taskapi.Principal, submission taskapi.Submission) (taskapi.Handle, error)
	ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error)
	FenceClaimed(ctx context.Context, taskID, workerID string) (taskapi.Lease, error)
	RenewClaimed(ctx context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error)
	CompleteClaimed(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error
	FailClaimed(ctx context.Context, lease taskapi.Lease, status, reason string) error
	Snapshot(ctx context.Context, principal taskapi.Principal, taskID string) (taskapi.TaskSnapshot, error)
}

var (
	_ agentWorkerExecutionIdentity = (*identity.Module)(nil)
	_ agentWorkerExecutionTasks    = (*task.Module)(nil)
	_ agentWorkerModelStepBackend  = agentWorkerModelStepRunner(nil)
)

// AgentWorkerExecutionConfig is the deployment configuration for the platform
// execution routes. PlatformToken and DelegationKey are shared with the
// gateway/service identity (B02 §1). AgentWorkerExecutionConfigFromEnv
// supplies the defaults (ControlLeaseTTL 120 seconds, ClockSkew 5 seconds);
// ClockSkew is otherwise used as given, so an explicit zero is honored.
type AgentWorkerExecutionConfig struct {
	PlatformToken   string
	DelegationKey   string
	ControlLeaseTTL time.Duration
	ClockSkew       time.Duration
	Now             func() time.Time
}

// AgentWorkerExecutionConfigFromEnv reads the B02 §1 variables from lookup:
// BASHART_AGENT_PLATFORM_TOKEN and BASHART_AGENT_DELEGATION_KEY are required;
// BASHART_AGENT_CONTROL_LEASE_TTL_SECONDS defaults to 120 and
// BASHART_AGENT_CLOCK_SKEW_MS defaults to 5000. Errors name only the variable,
// never its value.
func AgentWorkerExecutionConfigFromEnv(lookup func(string) string) (AgentWorkerExecutionConfig, error) {
	if lookup == nil {
		return AgentWorkerExecutionConfig{}, errors.New("assembly: agent worker execution config requires an env lookup")
	}
	cfg := AgentWorkerExecutionConfig{
		PlatformToken:   strings.TrimSpace(lookup(agentWorkerExecutionEnvPlatformToken)),
		DelegationKey:   strings.TrimSpace(lookup(agentWorkerExecutionEnvDelegationKey)),
		ControlLeaseTTL: agentWorkerExecutionDefaultLeaseTTL,
		ClockSkew:       agentgateway.DefaultClockSkew,
	}
	if cfg.PlatformToken == "" {
		return AgentWorkerExecutionConfig{}, fmt.Errorf("assembly: %s is required", agentWorkerExecutionEnvPlatformToken)
	}
	if cfg.DelegationKey == "" {
		return AgentWorkerExecutionConfig{}, fmt.Errorf("assembly: %s is required", agentWorkerExecutionEnvDelegationKey)
	}
	if raw := strings.TrimSpace(lookup(agentWorkerExecutionEnvLeaseTTL)); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return AgentWorkerExecutionConfig{}, fmt.Errorf("assembly: %s must be a positive integer number of seconds", agentWorkerExecutionEnvLeaseTTL)
		}
		cfg.ControlLeaseTTL = time.Duration(seconds) * time.Second
	}
	var err error
	if cfg.ClockSkew, err = parseAgentWorkerClockSkewEnv(lookup); err != nil {
		return AgentWorkerExecutionConfig{}, err
	}
	return cfg, nil
}

// parseAgentWorkerClockSkewEnv parses BASHART_AGENT_CLOCK_SKEW_MS. An unset
// variable yields agentgateway.DefaultClockSkew; an explicit non-negative
// integer in milliseconds (including 0) is returned unchanged. Errors name
// only the variable, never its value.
func parseAgentWorkerClockSkewEnv(lookup func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(lookup(agentWorkerExecutionEnvClockSkew))
	if raw == "" {
		return agentgateway.DefaultClockSkew, nil
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("assembly: %s must be a non-negative integer number of milliseconds", agentWorkerExecutionEnvClockSkew)
		}
	}
	millis, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || millis > int64((1<<63-1)/int64(time.Millisecond)) {
		return 0, fmt.Errorf("assembly: %s must be a non-negative integer number of milliseconds", agentWorkerExecutionEnvClockSkew)
	}
	return time.Duration(millis) * time.Millisecond, nil
}

// AgentWorkerExecutionDeps is the composition-root input for the execution
// routes. Workbench supplies the real Task module, Identity module and (unless
// ModelSteps overrides it) the real model-step runner built by
// NewAgentModelStepRunner.
type AgentWorkerExecutionDeps struct {
	Workbench *Workbench
	Config    AgentWorkerExecutionConfig
	// Catalog optionally supplies the frozen tool catalog used to project
	// requested tool names onto provider `resolved_tools` schemas.
	Catalog *toolcatalog.T
	// ModelSteps optionally overrides the real runner built from Workbench.
	// Nil uses NewAgentModelStepRunner(Workbench).
	ModelSteps agentWorkerModelStepRunner
}

// agentWorkerExecutionPorts is the validated internal dependency statement;
// tests build it with fakes and production builds it from Workbench.
type agentWorkerExecutionPorts struct {
	platformToken string
	delegationKey string
	leaseTTL      time.Duration
	clockSkew     time.Duration
	now           func() time.Time
	identity      agentWorkerExecutionIdentity
	tasks         agentWorkerExecutionTasks
	modelSteps    agentWorkerModelStepBackend
}

// AgentWorkerExecutionHandler serves the five B02 §3.1 execution endpoints.
// It is immutable after construction and safe for concurrent requests.
type AgentWorkerExecutionHandler struct {
	platformToken string
	delegationKey string
	leaseTTL      time.Duration
	clockSkew     time.Duration
	now           func() time.Time
	identity      agentWorkerExecutionIdentity
	tasks         agentWorkerExecutionTasks
	modelSteps    agentWorkerModelStepBackend
}

func newAgentWorkerExecutionHandler(ports agentWorkerExecutionPorts) (*AgentWorkerExecutionHandler, error) {
	if ports.platformToken = strings.TrimSpace(ports.platformToken); ports.platformToken == "" {
		return nil, errors.New("assembly: agent worker execution platform token is required")
	}
	if ports.delegationKey == "" {
		return nil, errors.New("assembly: agent worker execution delegation key is required")
	}
	if ports.leaseTTL <= 0 {
		ports.leaseTTL = agentWorkerExecutionDefaultLeaseTTL
	}
	if ports.clockSkew < 0 {
		return nil, errors.New("assembly: agent worker execution clock skew must not be negative")
	}
	if ports.now == nil {
		ports.now = time.Now
	}
	if ports.identity == nil || ports.tasks == nil || ports.modelSteps == nil {
		return nil, errors.New("assembly: agent worker execution requires Identity, Task and model-step ports")
	}
	return &AgentWorkerExecutionHandler{
		platformToken: ports.platformToken, delegationKey: ports.delegationKey,
		leaseTTL: ports.leaseTTL, clockSkew: ports.clockSkew, now: ports.now,
		identity: ports.identity, tasks: ports.tasks, modelSteps: ports.modelSteps,
	}, nil
}

// NewAgentWorkerExecutionHandler builds the real handler over an assembled
// Workbench. It fails closed when Task or Identity is missing, the platform
// token/delegation key is unconfigured, or the real model-step runner cannot be
// constructed.
func NewAgentWorkerExecutionHandler(deps AgentWorkerExecutionDeps) (*AgentWorkerExecutionHandler, error) {
	w := deps.Workbench
	if w == nil || w.Task == nil || w.Slice1 == nil || w.Slice1.Identity == nil {
		return nil, errors.New("assembly: agent worker execution requires a Workbench with Task and Identity")
	}
	var modelSteps agentWorkerModelStepBackend
	if deps.ModelSteps != nil {
		modelSteps = deps.ModelSteps
	} else {
		runner, err := newAgentModelStepRunnerWithCatalog(w, deps.Catalog)
		if err != nil {
			return nil, fmt.Errorf("assembly: agent worker execution model-step runner: %w", err)
		}
		modelSteps = runner
	}
	return newAgentWorkerExecutionHandler(agentWorkerExecutionPorts{
		platformToken: deps.Config.PlatformToken, delegationKey: deps.Config.DelegationKey,
		leaseTTL: deps.Config.ControlLeaseTTL, clockSkew: deps.Config.ClockSkew, now: deps.Config.Now,
		identity: w.Slice1.Identity, tasks: w.Task, modelSteps: modelSteps,
	})
}

// Register mounts exactly the five B02 §3.1 execution paths on mux. Go 1.22+
// method patterns keep each path independent from other platform handlers
// (B04/B06) mounted on the same mux. No public route is added.
func (h *AgentWorkerExecutionHandler) Register(mux *http.ServeMux) error {
	if h == nil {
		return errors.New("assembly: agent worker execution handler is nil")
	}
	if mux == nil {
		return errors.New("assembly: agent worker execution routes require an HTTP mux")
	}
	mux.Handle("POST "+agentWorkerExecutionPathSubmit, http.HandlerFunc(h.handleControlSubmit))
	mux.Handle("POST "+agentWorkerExecutionPathClaim, http.HandlerFunc(h.handleControlClaim))
	mux.Handle("POST "+agentWorkerExecutionPathRenew, http.HandlerFunc(h.handleControlRenew))
	mux.Handle("POST "+agentWorkerExecutionPathRelease, http.HandlerFunc(h.handleControlRelease))
	mux.Handle("POST "+agentWorkerExecutionPathModelStep, http.HandlerFunc(h.handleModelStep))
	return nil
}

// ServeHTTP allows the handler to be mounted directly; it accepts only the
// five POST paths and answers every other request with a classified envelope.
func (h *AgentWorkerExecutionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "internal error", false))
		return
	}
	if r == nil || r.Method != http.MethodPost {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusMethodNotAllowed, "invalid", "method not allowed", false))
		return
	}
	switch r.URL.Path {
	case agentWorkerExecutionPathSubmit:
		h.handleControlSubmit(w, r)
	case agentWorkerExecutionPathClaim:
		h.handleControlClaim(w, r)
	case agentWorkerExecutionPathRenew:
		h.handleControlRenew(w, r)
	case agentWorkerExecutionPathRelease:
		h.handleControlRelease(w, r)
	case agentWorkerExecutionPathModelStep:
		h.handleModelStep(w, r)
	default:
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusNotFound, "not_found", "route not found", false))
	}
}

func (h *AgentWorkerExecutionHandler) nowUTC() time.Time {
	if h == nil || h.now == nil {
		return time.Now().UTC()
	}
	return h.now().UTC()
}

// authenticate applies the shared service token + contract version check and,
// unless allowServiceOnly, requires a valid user delegation. A supplied
// delegation is always verified even on service-only endpoints.
func (h *AgentWorkerExecutionHandler) authenticate(r *http.Request, allowServiceOnly bool) (agentgateway.DelegationClaims, error) {
	claims, perr := agentgatewayhttp.VerifyPlatformAuth(r, h.platformToken, []byte(h.delegationKey), h.nowUTC(), h.clockSkew, allowServiceOnly)
	if perr != nil {
		return agentgateway.DelegationClaims{}, perr
	}
	return claims, nil
}

// decodeAgentWorkerRequest strictly decodes one bounded JSON object.
func decodeAgentWorkerRequest(r *http.Request, dst any, maxBytes int64) error {
	if r == nil || r.Body == nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is required", false)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body could not be read", false)
	}
	if int64(len(body)) > maxBytes {
		return agentgatewayhttp.NewPlatformError(http.StatusRequestEntityTooLarge, "invalid", "request body is too large", false)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is required", false)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body is invalid", false)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "request body must contain a single JSON object", false)
	}
	return nil
}

func agentWorkerExecutionValidID(value string) bool {
	return value != "" && value == strings.TrimSpace(value)
}

func requireAgentWorkerExecutionField(field, value string) error {
	if !agentWorkerExecutionValidID(value) {
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", field+" is required and must be a trimmed non-empty string", false)
	}
	return nil
}

func agentWorkerExecutionOwnerInactiveError() *agentgateway.PlatformError {
	return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner account is not active", false)
}

func agentWorkerExecutionForbiddenError(message string) *agentgateway.PlatformError {
	return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "forbidden", message, false)
}

func agentWorkerExecutionLeaseLostError(message string) *agentgateway.PlatformError {
	return agentgatewayhttp.NewPlatformError(http.StatusConflict, "lease_lost", message, false)
}

func agentWorkerExecutionInvalidError(message string) *agentgateway.PlatformError {
	return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", message, false)
}

func agentWorkerExecutionUnavailableError(message string) *agentgateway.PlatformError {
	return agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", message, true)
}

// requireActiveOwner mints the current background principal for owner and
// requires an active account. It is the single owner-status gate; the durable
// target permission is checked separately by authorizeOwnerTarget.
func (h *AgentWorkerExecutionHandler) requireActiveOwner(ctx context.Context, owner string) (identityapi.Principal, error) {
	principal, err := h.identity.TaskPrincipal(ctx, owner)
	if err != nil {
		if errors.Is(err, identityapi.ErrUnavailable) {
			return identityapi.Principal{}, agentWorkerExecutionUnavailableError("owner identity check is unavailable")
		}
		return identityapi.Principal{}, agentWorkerExecutionOwnerInactiveError()
	}
	if strings.TrimSpace(principal.UserID) == "" || principal.UserID != owner || principal.Status != "active" {
		return identityapi.Principal{}, agentWorkerExecutionOwnerInactiveError()
	}
	return principal, nil
}

// authorizeOwnerTarget re-checks the live identity permission for the agent
// target bound to owner. Identity is fail-closed; any non-unavailable error is
// a denial.
func (h *AgentWorkerExecutionHandler) authorizeOwnerTarget(ctx context.Context, principal identityapi.Principal, owner string) error {
	err := h.identity.Authorize(ctx, principal, identityapi.AccessRequest{
		Kind: agentWorkerExecutionControlTargetKind, Capability: identityapi.Capability("write"), Owners: []string{owner},
	})
	if err == nil {
		return nil
	}
	if errors.Is(err, identityapi.ErrUnavailable) {
		return agentWorkerExecutionUnavailableError("owner target authorization is unavailable")
	}
	return agentWorkerExecutionForbiddenError("owner or target is not authorized for the agent control lease")
}

// agentWorkerExecutionLeaseError maps Task fence/lease errors uniformly. A
// lost/invalid/missing lease is always lease_lost (non-retryable); every other
// error stays retryable so the Node worker can retry an idempotent renewal.
func agentWorkerExecutionLeaseError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrLeaseLost), errors.Is(err, taskapi.ErrLeaseInvalid), errors.Is(err, taskapi.ErrNotFound):
		return agentWorkerExecutionLeaseLostError("control lease is no longer valid")
	case errors.Is(err, taskapi.ErrDenied):
		return agentWorkerExecutionForbiddenError("control lease is not authorized")
	case errors.Is(err, taskapi.ErrInvalid):
		return agentWorkerExecutionInvalidError("control lease request is invalid")
	default:
		return agentWorkerExecutionUnavailableError("control lease service is unavailable")
	}
}

// agentWorkerExecutionControlLeaseValid verifies the fenced lease is the
// unbilled agent.run control lease for owner and worker. It never trusts the
// request body alone: every field comes from Task's fenced read.
func agentWorkerExecutionControlLeaseValid(lease taskapi.Lease, workerID, owner string) bool {
	if !agentWorkerExecutionValidID(workerID) || !agentWorkerExecutionValidID(owner) {
		return false
	}
	return lease.TaskID != "" && lease.WorkerID == workerID && lease.Epoch > 0 &&
		lease.UserID == owner && lease.ConsumerKind == agentWorkerExecutionTaskConsumerKind &&
		lease.TargetKind == agentWorkerExecutionControlTargetKind && lease.TargetID == owner &&
		strings.TrimSpace(lease.BillingOrderID) == "" && lease.AuthorizedMicrocredits == 0 &&
		!lease.ExpiresAt.IsZero()
}

// agentWorkerExecutionControlSnapshotValid verifies the unified Task snapshot
// is the unbilled agent.run control task bound to owner and run.
func agentWorkerExecutionControlSnapshotValid(snapshot taskapi.TaskSnapshot, owner, runID string) bool {
	return agentWorkerExecutionValidID(owner) && agentWorkerExecutionValidID(runID) &&
		snapshot.UserID == owner && snapshot.Type == agentWorkerExecutionRunTaskType &&
		snapshot.ConsumerKind == agentWorkerExecutionTaskConsumerKind &&
		snapshot.TargetKind == agentWorkerExecutionControlTargetKind && snapshot.TargetID == owner &&
		snapshot.BusinessRef == runID && snapshot.Execution.Unbilled &&
		strings.TrimSpace(snapshot.Billing.OrderID) == ""
}

// agentWorkerClaim is the wire claim object shared by control/claim and
// control/renew. TaskID and LeaseID are the same value under the old Task
// mapping; Fence is the Task execution epoch; ExpiresAt is Task's real lease
// expiry in UTC RFC3339Nano format.
type agentWorkerClaim struct {
	TaskID          string              `json:"task_id"`
	LeaseID         string              `json:"lease_id"`
	Fence           int64               `json:"fence"`
	RunID           string              `json:"run_id"`
	OwnerUserID     string              `json:"owner_user_id"`
	Scope           agentWorkerScopeRef `json:"scope"`
	ExpiresAt       string              `json:"expires_at"`
	CancelRequested bool                `json:"cancel_requested"`
}

// agentWorkerClaimFromClaim validates a claimed Task lease and projects it to
// the wire claim. Any mismatch is an internal invariant failure; the caller
// must not hand its lease to the worker.
func agentWorkerClaimFromClaim(claim taskapi.Claim, workerID string) (*agentWorkerClaim, error) {
	task := claim.Task
	lease := claim.Lease
	if task.TaskID == "" || task.TaskID != lease.TaskID || !agentWorkerExecutionValidID(task.UserID) ||
		task.OwnerKind != "user" || task.ConsumerKind != agentWorkerExecutionTaskConsumerKind ||
		task.Capability != agentWorkerExecutionRunCapability || task.TaskType != agentWorkerExecutionRunTaskType ||
		task.TargetKind != agentWorkerExecutionControlTargetKind || task.TargetID != task.UserID ||
		!agentWorkerExecutionValidID(task.BusinessRef) || !task.Unbilled ||
		strings.TrimSpace(task.BillingOrderID) != "" || task.AuthorizedMicrocredits != 0 ||
		task.TaskEpoch <= 0 || lease.Epoch != task.TaskEpoch || lease.WorkerID != workerID ||
		lease.UserID != task.UserID || lease.ConsumerKind != agentWorkerExecutionTaskConsumerKind ||
		lease.TargetKind != agentWorkerExecutionControlTargetKind || lease.TargetID != task.UserID ||
		strings.TrimSpace(lease.BillingOrderID) != "" || lease.AuthorizedMicrocredits != 0 ||
		lease.ExpiresAt.IsZero() {
		return nil, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "claimed task is not a valid agent control lease", false)
	}
	scope, ok := agentWorkerControlScopeFromInput(task.InputJSON, task.BusinessRef)
	if !ok {
		return nil, agentWorkerExecutionLeaseLostError("control lease scope binding is invalid")
	}
	return &agentWorkerClaim{
		TaskID: lease.TaskID, LeaseID: lease.TaskID, Fence: lease.Epoch, RunID: task.BusinessRef,
		OwnerUserID: task.UserID, Scope: scope, ExpiresAt: lease.ExpiresAt.UTC().Format(time.RFC3339Nano),
		CancelRequested: lease.CancelRequested,
	}, nil
}

// agentWorkerClaimFromRenewedLease projects a renewed fenced lease to the same
// wire claim object. The owner and run id were already verified against the
// Task snapshot before renewal.
func agentWorkerClaimFromRenewedLease(lease taskapi.Lease, workerID, owner, runID string) (*agentWorkerClaim, error) {
	if !agentWorkerExecutionControlLeaseValid(lease, workerID, owner) {
		return nil, agentWorkerExecutionLeaseLostError("control lease is no longer valid")
	}
	return &agentWorkerClaim{
		TaskID: lease.TaskID, LeaseID: lease.TaskID, Fence: lease.Epoch, RunID: runID,
		OwnerUserID: owner, ExpiresAt: lease.ExpiresAt.UTC().Format(time.RFC3339Nano),
		CancelRequested: lease.CancelRequested,
	}, nil
}

func agentWorkerControlScopeFromInput(raw json.RawMessage, runID string) (agentWorkerScopeRef, bool) {
	var input struct {
		RunID   string `json:"run_id"`
		Options struct {
			Scope *agentWorkerScopeRef `json:"scope"`
		} `json:"options"`
	}
	if json.Unmarshal(raw, &input) != nil || input.RunID != runID || input.Options.Scope == nil || !agentWorkerScopeUsable(*input.Options.Scope) {
		return agentWorkerScopeRef{}, false
	}
	return *input.Options.Scope, true
}

func agentWorkerControlScopeMatchesInput(raw json.RawMessage, runID string, scope agentWorkerScopeRef) bool {
	bound, ok := agentWorkerControlScopeFromInput(raw, runID)
	return ok && bound == scope
}
