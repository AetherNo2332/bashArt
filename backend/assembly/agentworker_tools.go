package assembly

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/agentgateway"
	agentgatewayapi "bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/operations"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	identityapi "bashart/backend/capability/identity/api"
	skillsagent "bashart/backend/capability/skills/surface/agent"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/toolapi"
)

// AgentWorkerControlRef is the trusted control-lease triple forwarded by Node
// on every user-scoped execution call. The injected verifier re-checks it with
// the live Task lease and fence; this package never treats the values as proof.
type AgentWorkerControlRef struct {
	WorkerID string `json:"worker_id"`
	LeaseID  string `json:"lease_id"`
	Fence    int64  `json:"fence"`
}

// AgentWorkerVerifyControl is injected by the composition root (B05 supplies
// the live Task lease/fence check; tests fake it). It must verify that
// control is the current, unexpired lease holder for owner/run. Returning a
// *agentgateway.PlatformError (for example lease_lost/owner_inactive)
// preserves that classification; any other error is rejected as lease_lost.
type AgentWorkerVerifyControl func(ctx context.Context, ownerUserID, runID string, scope agentWorkerScopeRef, control AgentWorkerControlRef) error

// NewAgentWorkerOperationJournal adapts a standard database/sql pool and the
// configured driver name ("postgres"/"pgx" or "sqlite") into the journal port.
// The process root calls it once and injects the result into the platform deps.
func NewAgentWorkerOperationJournal(db *sql.DB, dialect string, now func() time.Time) (*operations.T, error) {
	if db == nil {
		return nil, errors.New("assembly: agent platform operation journal requires a database")
	}
	handle, err := sqldb.Open(db, dialect)
	if err != nil {
		return nil, fmt.Errorf("assembly: unsupported agent platform operation journal dialect: %w", err)
	}
	return operations.New(operations.Deps{DB: handle, Now: now})
}

type agentWorkerApprovalInput struct {
	Credential string `json:"credential"`
}

type agentWorkerToolInvokeRequest struct {
	PreviewOnly bool                   `json:"preview_only"`
	OwnerUserID string                 `json:"owner_user_id"`
	RunID       string                 `json:"run_id"`
	OperationID string                 `json:"operation_id"`
	IdemKey     string                 `json:"idem_key"`
	Control     *AgentWorkerControlRef `json:"control"`
	ToolName    string                 `json:"tool_name"`
	ToolVersion int                    `json:"tool_version"`
	// SkillVersionID is a trusted envelope pin for immutable-version tools
	// (skill.file.read). It is never read from model args.
	SkillVersionID string                    `json:"skill_version_id"`
	Args           json.RawMessage           `json:"args"`
	Scope          *agentWorkerScopeRef      `json:"scope"`
	Approval       *agentWorkerApprovalInput `json:"approval"`
}

type agentWorkerToolResultRequest struct {
	OwnerUserID string `json:"owner_user_id"`
	RunID       string `json:"run_id"`
	OperationID string `json:"operation_id"`
	IdemKey     string `json:"idem_key"`
}

type agentWorkerToolError struct {
	Class     string `json:"class"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// agentWorkerToolResult is the frozen HTTP 200 business result of
// /tools/invoke. status=ok|denied|error; only a real provider outcome produces
// this shape, never a platform validation, approval or lease failure.
type agentWorkerToolResult struct {
	Status  string                `json:"status"`
	Content []toolapi.Content     `json:"content"`
	Error   *agentWorkerToolError `json:"error,omitempty"`
	Cost    []toolapi.CostRecord  `json:"cost,omitempty"`
}

type agentWorkerToolResultResponse struct {
	Found  bool            `json:"found"`
	Status string          `json:"status,omitempty"`
	Result json.RawMessage `json:"result"`
}

type agentWorkerOperationBinding struct {
	OwnerUserID    string              `json:"owner_user_id"`
	RunID          string              `json:"run_id"`
	OperationID    string              `json:"operation_id"`
	ToolName       string              `json:"tool_name"`
	ToolVersion    int                 `json:"tool_version"`
	ArgsDigest     string              `json:"args_digest"`
	SkillVersionID string              `json:"skill_version_id"`
	Scope          agentWorkerScopeRef `json:"scope"`
}

// agentWorkerMaxSkillVersionIDLength bounds the trusted version pin envelope.
const agentWorkerMaxSkillVersionIDLength = 256

// agentWorkerSkillVersionIDValid accepts an absent pin or a bounded opaque
// version id without control characters. Whether a pin is required is decided
// from the resolved tool spec.
func agentWorkerSkillVersionIDValid(pin string) bool {
	if len(pin) > agentWorkerMaxSkillVersionIDLength {
		return false
	}
	for _, r := range pin {
		if r < 0x20 || r == 0x7f || r == ' ' {
			return false
		}
	}
	return true
}

// agentWorkerOperationBindingDigest binds the whole request (owner, run,
// operation, tool identity, canonical args digest and target scope) so a
// reused idem_key with any differing parameter is an idempotency conflict.
func agentWorkerOperationBindingDigest(binding agentWorkerOperationBinding) (string, error) {
	body, err := json.Marshal(binding)
	if err != nil {
		return "", err
	}
	canonical, err := agentWorkerCanonicalJSON(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// agentWorkerCanonicalArguments requires args to be a JSON object (absent
// means {}) and returns its canonical compact form. The same bytes are hashed
// for the approval call_digest and handed to the provider.
func agentWorkerCanonicalArguments(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = json.RawMessage("{}")
	}
	canonical, err := agentWorkerCanonicalJSON(trimmed)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(canonical, &obj); err != nil || obj == nil {
		return nil, errors.New("args must be a JSON object")
	}
	return json.RawMessage(canonical), nil
}

func (h *AgentWorkerPlatform) serveAgentWorkerToolInvoke(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var req agentWorkerToolInvokeRequest
	if err := agentWorkerDecodeJSON(r, agentWorkerMaxInvokeBodyBytes, &req); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	owner := strings.TrimSpace(req.OwnerUserID)
	if owner == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id is required", false))
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, owner); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	runID := strings.TrimSpace(req.RunID)
	if runID == "" || len(runID) > agentWorkerMaxRunIDLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "run_id is required", false))
		return
	}
	operationID := strings.TrimSpace(req.OperationID)
	if operationID == "" || len(operationID) > agentWorkerMaxOperationIDLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "operation_id is required", false))
		return
	}
	idemKey := strings.TrimSpace(req.IdemKey)
	if idemKey == "" || len(idemKey) > agentWorkerMaxIdemKeyLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "idem_key is required", false))
		return
	}
	toolName := strings.TrimSpace(req.ToolName)
	if toolName == "" || len(toolName) > agentWorkerMaxToolNameLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "tool_name is required", false))
		return
	}
	if req.ToolVersion < 1 {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "tool_version must be positive", false))
		return
	}
	if req.Scope == nil || strings.TrimSpace(req.Scope.Type) == "" || strings.TrimSpace(req.Scope.ID) == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "scope.type and scope.id are required", false))
		return
	}
	scope := agentWorkerScopeRef{Type: strings.TrimSpace(req.Scope.Type), ID: strings.TrimSpace(req.Scope.ID)}
	if len(scope.Type) > 64 || len(scope.ID) > agentWorkerMaxScopeIDLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "scope is invalid", false))
		return
	}
	if req.Control == nil || strings.TrimSpace(req.Control.WorkerID) == "" || strings.TrimSpace(req.Control.LeaseID) == "" ||
		req.Control.Fence < 1 || len(req.Control.WorkerID) > agentWorkerMaxWorkerIDLength || len(req.Control.LeaseID) > agentWorkerMaxRunIDLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "control worker_id, lease_id and fence are required", false))
		return
	}
	control := AgentWorkerControlRef{
		WorkerID: strings.TrimSpace(req.Control.WorkerID),
		LeaseID:  strings.TrimSpace(req.Control.LeaseID),
		Fence:    req.Control.Fence,
	}
	args, aerr := agentWorkerCanonicalArguments(req.Args)
	if aerr != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "args must be a JSON object", false))
		return
	}
	if len(args) > 1<<20 {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "args are too large", false))
		return
	}
	skillVersionID := strings.TrimSpace(req.SkillVersionID)
	if !agentWorkerSkillVersionIDValid(skillVersionID) {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "skill_version_id is invalid", false))
		return
	}

	// Live account state: a suspended, missing or mismatched principal is
	// rejected before any tool lookup, journal write or provider call.
	principal, oerr := h.owners.TaskPrincipal(r.Context(), owner)
	if oerr != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(oerr, identityapi.ErrDenied) || errors.Is(oerr, identityapi.ErrUnauthenticated) {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "owner directory is unavailable", true))
		return
	}
	if principal.Status != "active" || principal.UserID != owner {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
		return
	}

	// The control triple is verified live on every invoke, including replays.
	if verr := h.verifyControl(r.Context(), owner, runID, scope, control); verr != nil {
		if r.Context().Err() != nil {
			return
		}
		var platformErr *agentgateway.PlatformError
		if errors.As(verr, &platformErr) && platformErr != nil {
			agentgatewayhttp.WritePlatformError(w, platformErr)
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusConflict, "lease_lost", "control lease verification failed", false))
		return
	}

	// Exact live catalog name+version: an old or unknown version is never
	// silently upgraded or resolved to another provider.
	spec, provider, rerr := h.catalog.Resolve(toolapi.Name(toolName), req.ToolVersion)
	if rerr != nil || provider == nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "tool is not available at the requested version", false))
		return
	}
	if !agentWorkerToolSurfaceMatches(spec.Surfaces) {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "forbidden", "tool is not available on the agent surface", false))
		return
	}
	if !agentWorkerScopeUsable(scope) || !agentWorkerToolAllowedInScope(spec, scope.Type) {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "scope_not_enabled", "scope is not enabled for this tool", false))
		return
	}
	// Immutable-version tools require the trusted envelope pin; a missing pin
	// fails closed before authorization, approval or the journal are touched.
	if (toolName == skillsagent.ToolFileRead || toolName == skillsagent.ToolFileList) && skillVersionID == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "skill_version_id is required for this tool", false))
		return
	}

	// Re-check current target authorization in Identity before the side effect;
	// the business provider still authorizes the concrete target itself.
	targetKind := agentWorkerIdentityTargetKind(scope.Type)
	if targetKind == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "scope_not_enabled", "scope is not enabled", false))
		return
	}
	capability := identityapi.Capability("read")
	if spec.Write {
		capability = identityapi.Capability("write")
	}
	if aerr := h.owners.Authorize(r.Context(), principal, identityapi.AccessRequest{
		Kind: targetKind, Capability: capability, Owners: []string{owner},
	}); aerr != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(aerr, identityapi.ErrUnavailable) {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "scope target authorization is unavailable", true))
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "forbidden", "scope target is not authorized", false))
		return
	}

	// Input schema is a platform validation: invalid args never become a
	// provider call, a business result or a durable intent.
	if err := validateAgentWorkerToolArgs(spec.InputSchema, args); err != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "args do not match the tool input schema", false))
		return
	}
	argsDigest, derr := agentWorkerArgsDigest(args)
	if derr != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "args are invalid", false))
		return
	}
	call := toolapi.Call{
		Name:   toolapi.Name(toolName),
		Run:    toolapi.RunRef{RunID: runID, LeaseID: control.LeaseID, Surface: "agent", ScopeType: scope.Type, ScopeID: scope.ID},
		Caller: toolapi.PrincipalView{UserID: owner},
		Args:   args, IdemKey: idemKey, VersionPin: skillVersionID,
	}
	if err := toolapi.ValidateCall(call); err != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "tool call is invalid", false))
		return
	}

	if req.PreviewOnly {
		if !spec.Write && spec.Approval == toolapi.ApprovalNone {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "this tool does not require approval", false))
			return
		}
		preview, err := previewAgentWorkerApproval(r.Context(), provider, call, argsDigest)
		if err != nil {
			writeAgentWorkerJSON(w, agentWorkerToolErrorResult(err))
			return
		}
		writeAgentWorkerJSON(w, preview)
		return
	}
	bindingDigest, bderr := agentWorkerOperationBindingDigest(agentWorkerOperationBinding{
		OwnerUserID: owner, RunID: runID, OperationID: operationID, ToolName: toolName,
		ToolVersion: req.ToolVersion, ArgsDigest: argsDigest, SkillVersionID: skillVersionID, Scope: scope,
	})
	if bderr != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "operation binding could not be computed", false))
		return
	}
	scopeJSONBytes, _ := json.Marshal(scope)
	scopeJSON := string(scopeJSONBytes)

	// Replay / conflict / unknown handling happens before approval so a stored
	// real result is returned as-is and an existing intent is never re-armed.
	existing, found, gerr := h.journal.Get(r.Context(), owner, idemKey)
	if gerr != nil {
		if r.Context().Err() != nil {
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "operation journal is unavailable", true))
		return
	}
	if found {
		if !agentWorkerOperationMatches(existing, owner, runID, operationID, toolName, req.ToolVersion, bindingDigest, scopeJSON) {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusConflict, "idempotency_conflict", "idem_key was reused with a different request", false))
			return
		}
		h.writeAgentWorkerExistingOperation(w, existing)
		return
	}

	// Approval gate: any write tool or any approval!=none policy requires a
	// valid Go-signed credential bound to this exact operation. There is no
	// by_policy auto-allow and no fallback to Node's own approved flag.
	if spec.Write && req.Approval != nil {
		preview, err := previewAgentWorkerApproval(r.Context(), provider, call, argsDigest)
		if err != nil {
			writeAgentWorkerJSON(w, agentWorkerToolErrorResult(err))
			return
		}
		argsDigest = preview.CallDigest
		call.MaxChargeMicrocredits = preview.MaxChargeMicrocredits
	}
	if err := h.checkAgentWorkerToolApproval(&req, owner, scope, spec, argsDigest); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}

	intent := operations.Intent{
		OwnerUserID: owner, IdemKey: idemKey, RunID: runID, OperationID: operationID,
		ToolName: toolName, ToolVersion: req.ToolVersion,
		RequestDigest: bindingDigest, ScopeJSON: scopeJSON,
	}
	entry, created, berr := h.journal.Begin(r.Context(), intent)
	if berr != nil {
		if r.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(berr, operations.ErrIdempotencyConflict):
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusConflict, "idempotency_conflict", "idem_key was reused with a different request", false))
		case errors.Is(berr, operations.ErrInvalid):
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "operation intent is invalid", false))
		default:
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "operation intent could not be recorded", true))
		}
		return
	}
	if !created {
		// A concurrent request recorded (or completed) this operation first.
		// Never call the provider a second time.
		if !agentWorkerOperationMatches(entry, owner, runID, operationID, toolName, req.ToolVersion, bindingDigest, scopeJSON) {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusConflict, "idempotency_conflict", "idem_key was reused with a different request", false))
			return
		}
		h.writeAgentWorkerExistingOperation(w, entry)
		return
	}

	// The intent is committed before the single provider call. From here on
	// the journal is authoritative: a lost response leaves intent, which is
	// reported as unknown instead of re-dispatching a side effect.
	result, invokeErr := provider.Invoke(r.Context(), call)
	var biz agentWorkerToolResult
	if invokeErr != nil {
		biz = agentWorkerToolErrorResult(invokeErr)
	} else {
		biz = agentWorkerToolResultFromAPI(result)
	}
	resultJSON, merr := json.Marshal(biz)
	if merr != nil {
		biz = agentWorkerToolErrorResult(errors.New("tool result could not be encoded"))
		resultJSON, _ = json.Marshal(biz)
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	var (
		stored     operations.Entry
		persistErr error
	)
	if biz.Status == "ok" {
		stored, persistErr = h.journal.Complete(persistCtx, owner, idemKey, bindingDigest, string(resultJSON))
	} else {
		errorJSON, _ := json.Marshal(biz.Error)
		stored, persistErr = h.journal.Fail(persistCtx, owner, idemKey, bindingDigest, string(resultJSON), string(errorJSON))
	}
	if persistErr != nil {
		switch {
		case errors.Is(persistErr, operations.ErrIdempotencyConflict):
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusConflict, "idempotency_conflict", "idem_key was reused with a different request", false))
		default:
			// The provider may have committed. Keep the row as intent and tell
			// the caller to reconcile through /tools/result before retrying.
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "tool result was not recorded; query tools/result before retrying", true))
		}
		return
	}
	if stored.Status == businessStatusToJournal(biz.Status) && stored.ResultJSON != "" {
		writeAgentWorkerStoredBusinessResult(w, stored.ResultJSON)
		return
	}
	writeAgentWorkerJSON(w, biz)
}

// writeAgentWorkerExistingOperation renders a stored row for /tools/invoke.
// A terminal row replays its real business result; an intent row returns the
// tools/result intent/unknown envelope and is never re-dispatched.
func (h *AgentWorkerPlatform) writeAgentWorkerExistingOperation(w http.ResponseWriter, entry operations.Entry) {
	switch entry.Status {
	case operations.StatusSucceeded, operations.StatusFailed:
		writeAgentWorkerStoredBusinessResult(w, entry.ResultJSON)
	case operations.StatusIntent:
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerToolResultResponse{Found: true, Status: operations.StatusIntent})
	default:
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "stored operation state is invalid", false))
	}
}

func (h *AgentWorkerPlatform) serveAgentWorkerToolResult(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var req agentWorkerToolResultRequest
	if err := agentWorkerDecodeJSON(r, agentWorkerMaxResultBodyBytes, &req); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	owner := strings.TrimSpace(req.OwnerUserID)
	if owner == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id is required", false))
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, owner); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	runID := strings.TrimSpace(req.RunID)
	operationID := strings.TrimSpace(req.OperationID)
	idemKey := strings.TrimSpace(req.IdemKey)
	if runID == "" || len(runID) > agentWorkerMaxRunIDLength || operationID == "" || len(operationID) > agentWorkerMaxOperationIDLength ||
		idemKey == "" || len(idemKey) > agentWorkerMaxIdemKeyLength {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "run_id, operation_id and idem_key are required", false))
		return
	}
	entry, found, gerr := h.journal.Get(r.Context(), owner, idemKey)
	if gerr != nil {
		if r.Context().Err() != nil {
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "operation journal is unavailable", true))
		return
	}
	// Cross-owner rows are keyed by owner and cannot be found. A row for a
	// different run/operation is not the requested operation and is reported
	// as not found, never as a result.
	if !found || entry.OwnerUserID != owner || entry.RunID != runID || entry.OperationID != operationID {
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	switch entry.Status {
	case operations.StatusIntent:
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerToolResultResponse{Found: true, Status: operations.StatusIntent})
	case operations.StatusSucceeded, operations.StatusFailed:
		if !json.Valid([]byte(entry.ResultJSON)) || strings.TrimSpace(entry.ResultJSON) == "" {
			agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "stored tool result is corrupt", false))
			return
		}
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerToolResultResponse{
			Found: true, Status: entry.Status, Result: json.RawMessage(entry.ResultJSON),
		})
	default:
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "stored operation state is invalid", false))
	}
}

func writeAgentWorkerStoredBusinessResult(w http.ResponseWriter, resultJSON string) {
	if !json.Valid([]byte(resultJSON)) || strings.TrimSpace(resultJSON) == "" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "stored tool result is corrupt", false))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(resultJSON))
}

func writeAgentWorkerJSON(w http.ResponseWriter, body any) {
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, body)
}

func agentWorkerOperationMatches(existing operations.Entry, owner, runID, operationID, toolName string, toolVersion int, bindingDigest, scopeJSON string) bool {
	return existing.OwnerUserID == owner && existing.RunID == runID && existing.OperationID == operationID &&
		existing.ToolName == toolName && existing.ToolVersion == toolVersion &&
		existing.RequestDigest == bindingDigest && existing.ScopeJSON == scopeJSON &&
		existing.Status != ""
}

func businessStatusToJournal(status string) string {
	if status == "ok" {
		return operations.StatusSucceeded
	}
	return operations.StatusFailed
}

type workerApprovalPreview struct {
	CallDigest            string `json:"call_digest"`
	Summary               string `json:"summary"`
	MaxChargeMicrocredits int64  `json:"-"`
}

func previewAgentWorkerApproval(ctx context.Context, provider toolapi.Provider, call toolapi.Call, argsDigest string) (workerApprovalPreview, error) {
	previewer, ok := provider.(toolapi.ApprovalPreviewer)
	if !ok {
		return workerApprovalPreview{CallDigest: argsDigest, Summary: string(call.Name)}, nil
	}
	quote, err := previewer.PreviewApproval(ctx, call)
	if err != nil {
		return workerApprovalPreview{}, err
	}
	if strings.TrimSpace(quote.Summary) == "" || quote.MaxChargeMicrocredits <= 0 {
		return workerApprovalPreview{}, errors.New("invalid approval preview")
	}
	bound, err := json.Marshal(struct {
		ArgsDigest string
		Quote      toolapi.ApprovalPreview
	}{argsDigest, quote})
	if err != nil {
		return workerApprovalPreview{}, err
	}
	sum := sha256.Sum256(bound)
	return workerApprovalPreview{CallDigest: hex.EncodeToString(sum[:]), Summary: quote.Summary, MaxChargeMicrocredits: quote.MaxChargeMicrocredits}, nil
}

func (h *AgentWorkerPlatform) checkAgentWorkerToolApproval(req *agentWorkerToolInvokeRequest, owner string, scope agentWorkerScopeRef, spec toolapi.Spec, argsDigest string) error {
	credential := ""
	if req.Approval != nil {
		credential = strings.TrimSpace(req.Approval.Credential)
	}
	required := spec.Write || spec.Approval != toolapi.ApprovalNone
	if !required {
		// A read-only approval=none tool never uses an approval credential.
		return nil
	}
	if credential == "" {
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "approval_required", "an approval credential is required for this tool", false)
	}
	claims, err := agentgateway.VerifyApproval(credential, h.approvalKey, h.now(), h.skew)
	if err != nil {
		// The shared verifier classifies an expired credential with a sentinel
		// distinct from malformed, forged or wrongly-bound tokens.
		if errors.Is(err, agentgatewayapi.ErrApprovalExpired) {
			return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "approval_expired", "approval credential has expired", false)
		}
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "approval_invalid", "approval credential is invalid", false)
	}
	if claims.OwnerUserID != owner || claims.RunID != req.RunID || claims.OperationID != req.OperationID ||
		claims.ToolName != req.ToolName || claims.ToolVersion != req.ToolVersion ||
		claims.CallDigest != argsDigest || claims.Target.Type != scope.Type || claims.Target.ID != scope.ID ||
		claims.DefinitionID != h.definitionID || claims.DefinitionVersion != h.definitionVersion {
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "approval_invalid", "approval credential does not match the operation", false)
	}
	return nil
}

func agentWorkerToolResultFromAPI(result toolapi.Result) agentWorkerToolResult {
	out := agentWorkerToolResult{Status: "ok", Content: make([]toolapi.Content, 0, len(result.Content))}
	for _, content := range result.Content {
		out.Content = append(out.Content, content)
	}
	if len(result.Cost) > 0 {
		out.Cost = make([]toolapi.CostRecord, 0, len(result.Cost))
		for _, cost := range result.Cost {
			out.Cost = append(out.Cost, cost)
		}
	}
	return out
}

// agentWorkerToolErrorResult maps a provider failure to the frozen business
// result: only *toolapi.Error carries a classified class; an unclassified
// provider error is an internal error with a generic message (raw error text
// is never echoed because it may carry provider/internal details).
func agentWorkerToolErrorResult(err error) agentWorkerToolResult {
	class, message, retryable := "internal", "tool execution failed", false
	var toolErr *toolapi.Error
	if errors.As(err, &toolErr) && toolErr != nil {
		class = toolErr.Class.String()
		if strings.TrimSpace(toolErr.Message) != "" {
			message = toolErr.Message
		}
		retryable = toolErr.Retryable
	}
	status := "error"
	if class == "denied" {
		status = "denied"
	}
	return agentWorkerToolResult{
		Status: status, Content: []toolapi.Content{},
		Error: &agentWorkerToolError{Class: class, Message: message, Retryable: retryable},
	}
}

func agentWorkerToolSurfaceMatches(surfaces []string) bool {
	if len(surfaces) == 0 {
		return true
	}
	for _, surface := range surfaces {
		if surface == "agent" {
			return true
		}
	}
	return false
}

// agentWorkerIdentityTargetKind maps the platform scope type to the registered
// Identity target kind. Drama work and episode scopes both authorize the drama
// target kind (drama_episode is not a registered Identity kind); the platform
// scope authorizes the owner's own user target, never a global alias.
func agentWorkerIdentityTargetKind(scopeType string) string {
	switch scopeType {
	case "platform", "home":
		return "user"
	case "asset":
		return "asset"
	case "canvas":
		return "canvas"
	case "drama", "drama_episode":
		return "drama"
	}
	return ""
}

// validateAgentWorkerToolArgs is the strict JSON Schema subset needed by the
// frozen tool catalog: object properties with required, additionalProperties
// denied, primitive types, enums, string length and numeric bounds. It mirrors
// the old runner helper so a frozen tool declaration validates identically.
func validateAgentWorkerToolArgs(schemaRaw, argsRaw json.RawMessage) error {
	if len(schemaRaw) == 0 {
		var obj map[string]any
		return json.Unmarshal(argsRaw, &obj)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaRaw, &schema); err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(argsRaw, &value); err != nil {
		return err
	}
	return validateAgentWorkerSchemaValue(schema, value)
}

func validateAgentWorkerSchemaValue(schema map[string]any, value any) error {
	if expected, ok := schema["type"].(string); ok {
		switch expected {
		case "object":
			if _, ok := value.(map[string]any); !ok {
				return errors.New("expected object")
			}
		case "array":
			if _, ok := value.([]any); !ok {
				return errors.New("expected array")
			}
		case "string":
			if _, ok := value.(string); !ok {
				return errors.New("expected string")
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return errors.New("expected boolean")
			}
		case "integer", "number":
			if _, ok := value.(float64); !ok {
				return errors.New("expected number")
			}
			if expected == "integer" {
				if n, ok := value.(float64); ok && n != float64(int64(n)) {
					return errors.New("expected integer")
				}
			}
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		matched := false
		for _, candidate := range enum {
			if reflect.DeepEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("value is not in enum")
		}
	}
	if obj, ok := value.(map[string]any); ok {
		required := map[string]bool{}
		if list, ok := schema["required"].([]any); ok {
			for _, item := range list {
				if key, ok := item.(string); ok {
					required[key] = true
					if _, present := obj[key]; !present {
						return fmt.Errorf("missing required field %q", key)
					}
				}
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		if allow, set := schema["additionalProperties"].(bool); set && !allow {
			for key := range obj {
				if _, allowed := properties[key]; !allowed {
					return fmt.Errorf("unknown field %q", key)
				}
			}
		}
		for key, rawProp := range properties {
			child, present := obj[key]
			if !present {
				continue
			}
			prop, ok := rawProp.(map[string]any)
			if !ok {
				continue
			}
			if err := validateAgentWorkerSchemaValue(prop, child); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
		}
	}
	if text, ok := value.(string); ok {
		n := int64(utf8.RuneCountInString(text))
		if min, ok := agentWorkerNumberAsInt64(schema["minLength"]); ok && n < min {
			return errors.New("string is too short")
		}
		if max, ok := agentWorkerNumberAsInt64(schema["maxLength"]); ok && n > max {
			return errors.New("string is too long")
		}
	}
	if number, ok := value.(float64); ok {
		if min, ok := agentWorkerNumberAsInt64(schema["minimum"]); ok && number < float64(min) {
			return errors.New("number is below minimum")
		}
		if max, ok := agentWorkerNumberAsInt64(schema["maximum"]); ok && number > float64(max) {
			return errors.New("number is above maximum")
		}
	}
	return nil
}

func agentWorkerNumberAsInt64(value any) (int64, bool) {
	n, ok := value.(float64)
	if !ok || n != float64(int64(n)) {
		return 0, false
	}
	return int64(n), true
}
