// Package internalagent is the /internal-agent HTTP surface of capability/agent:
// strict agentprotocol frame decode/encode, bearer worker authentication and
// routing of claim / renew / snapshot / cancel to the trusted control service.
// The worker token is verified here; the claimed worker id is the authenticated
// identity, never a value taken from the frame body.
package workerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"bashart/backend/foundation/agentprotocol"
)

// Lease is the fenced reference every run-scoped request carries.
type Lease struct {
	RunID   string `json:"run_id"`
	LeaseID string `json:"lease_id"`
	Fence   int64  `json:"fence"`
}

// Claim is the claim.result claim object.
type Claim struct {
	RunID          string    `json:"run_id"`
	LeaseID        string    `json:"lease_id"`
	Fence          int64     `json:"fence"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
}

// ClaimResult is the control outcome of one claim attempt.
type ClaimResult struct {
	Claim        *Claim `json:"claim"`
	RetryAfterMS int    `json:"retry_after_ms"`
}

// RenewResult reports the extended expiry and whether the server requested cancel.
type RenewResult struct {
	LeaseExpiresAt  time.Time `json:"lease_expires_at"`
	CancelRequested bool      `json:"cancel_requested"`
}

// SnapshotResult carries the frozen snapshot JSON object.
type SnapshotResult struct {
	Snapshot json.RawMessage `json:"snapshot"`
}

// CancelResult reports the terminal/canceled outcome of the cancel request.
type CancelResult struct {
	Status string `json:"status"`
}

// FrameError is a classified control failure returned by the Service.
type FrameError struct {
	Code    string
	Message string
}

func (e *FrameError) Error() string { return e.Message }

// Service is the trusted control surface behind the frames. It must verify the
// lease owner/run/fence inside its own store; HTTP only authenticates the worker
// and validates the wire frame.
type Service interface {
	Claim(ctx context.Context, workerID string, slotsFree int) (ClaimResult, error)
	Renew(ctx context.Context, workerID string, lease Lease) (RenewResult, error)
	Snapshot(ctx context.Context, workerID string, lease Lease) (SnapshotResult, error)
	Cancel(ctx context.Context, workerID string, lease Lease, reason string) (CancelResult, error)
}

// WriteGuard is the common pre-write gate the real control service implements
// for the remaining internal-agent write frames. A Service that has not wired
// those capabilities simply does not implement it; the handler then answers a
// classified stop error and never registers a success response.
type WriteGuard interface {
	GuardWrite(ctx context.Context, workerID string, lease Lease) error
}

func isWriteFrame(frameType string) bool {
	switch frameType {
	case agentprotocol.TypeModelStepRequest, agentprotocol.TypeToolBatchRequest,
		agentprotocol.TypeToolAdvanceRequest, agentprotocol.TypeCompactionRequest,
		agentprotocol.TypeEventsRequest, agentprotocol.TypeTerminalRequest:
		return true
	}
	return false
}

// Deps is the complete HTTP surface dependency statement.
type Deps struct {
	Service      Service
	Authenticate func(ctx context.Context, token string) (workerID string, err error)
}

// Handler serves the four control frames on /internal-agent/<op>.
type Handler struct {
	service Service
	auth    func(ctx context.Context, token string) (workerID string, err error)
}

// New validates both dependencies (fail closed on missing auth/service).
func New(deps Deps) (*Handler, error) {
	if deps.Service == nil || deps.Authenticate == nil {
		return nil, errors.New("agent/workerhttp: Service and Authenticate are required")
	}
	return &Handler{service: deps.Service, auth: deps.Authenticate}, nil
}

// Register mounts the prefix on the platform mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("/internal-agent/", h)
}

func bearer(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
		return "", false
	}
	return strings.TrimSpace(parts[1]), true
}

type errorFrame struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	Code     string `json:"code"`
	Class    string `json:"class"`
	Message  string `json:"message"`
}

func writeError(w http.ResponseWriter, code, message string) {
	if agentprotocol.ClassOf(code) == "" {
		code = agentprotocol.CodeInternal
	}
	writeJSON(w, errorFrame{
		Type: agentprotocol.TypeError, Protocol: agentprotocol.Protocol, Code: code,
		Class: agentprotocol.ClassOf(code), Message: message,
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

type claimRequest struct {
	WorkerID  string `json:"worker_id"`
	SlotsFree int    `json:"slots_free"`
}

type leaseRequest struct {
	Lease  Lease  `json:"lease"`
	Reason string `json:"reason"`
}

type claimResultFrame struct {
	Type         string `json:"type"`
	Protocol     string `json:"protocol"`
	Claim        *Claim `json:"claim"`
	RetryAfterMS int    `json:"retry_after_ms"`
}

type renewResultFrame struct {
	Type            string    `json:"type"`
	Protocol        string    `json:"protocol"`
	LeaseExpiresAt  time.Time `json:"lease_expires_at"`
	CancelRequested bool      `json:"cancel_requested"`
}

type snapshotResultFrame struct {
	Type     string          `json:"type"`
	Protocol string          `json:"protocol"`
	Snapshot json.RawMessage `json:"snapshot"`
}

type cancelResultFrame struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	Status   string `json:"status"`
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var fe *FrameError
	if errors.As(err, &fe) {
		writeError(w, fe.Code, fe.Message)
		return
	}
	if errors.Is(err, context.Canceled) {
		writeError(w, agentprotocol.CodeCanceled, "request canceled")
		return
	}
	writeError(w, agentprotocol.CodeInternal, "internal error")
}

// ServeHTTP implements the strict control frame paths.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := r.URL.Path
	var wantType string
	switch path {
	case "/internal-agent/claim":
		wantType = agentprotocol.TypeClaimRequest
	case "/internal-agent/renew":
		wantType = agentprotocol.TypeRenewRequest
	case "/internal-agent/snapshot":
		wantType = agentprotocol.TypeSnapshotRequest
	case "/internal-agent/cancel":
		wantType = agentprotocol.TypeCancelRequest
	case "/internal-agent/model-step":
		wantType = agentprotocol.TypeModelStepRequest
	case "/internal-agent/tool-batch":
		wantType = agentprotocol.TypeToolBatchRequest
	case "/internal-agent/tool-advance":
		wantType = agentprotocol.TypeToolAdvanceRequest
	case "/internal-agent/compaction":
		wantType = agentprotocol.TypeCompactionRequest
	case "/internal-agent/events":
		wantType = agentprotocol.TypeEventsRequest
	case "/internal-agent/terminal":
		wantType = agentprotocol.TypeTerminalRequest
	default:
		http.NotFound(w, r)
		return
	}
	token, ok := bearer(r.Header.Get("Authorization"))
	if !ok {
		writeError(w, agentprotocol.CodeUnauthenticated, "missing worker token")
		return
	}
	workerID, err := h.auth(r.Context(), token)
	if err != nil || strings.TrimSpace(workerID) == "" {
		writeError(w, agentprotocol.CodeUnauthenticated, "invalid worker token")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, agentprotocol.MaxFrameBytes+1))
	if err != nil || len(body) > agentprotocol.MaxFrameBytes {
		writeError(w, agentprotocol.CodeInvalidFrame, "frame too large")
		return
	}
	if err := agentprotocol.Validate(body); err != nil {
		code := agentprotocol.ErrorCode(err)
		if code == "" {
			code = agentprotocol.CodeInvalidFrame
		}
		writeError(w, code, err.Error())
		return
	}
	var env struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(body, &env)
	if env.Type != wantType {
		writeError(w, agentprotocol.CodeInvalidFrame, "frame type does not match the endpoint")
		return
	}

	ctx := r.Context()
	if wantType == agentprotocol.TypeClaimRequest {
		var req claimRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid claim frame")
			return
		}
		if req.WorkerID != workerID {
			writeError(w, agentprotocol.CodeForbidden, "worker id does not match the authenticated worker")
			return
		}
		result, err := h.service.Claim(ctx, workerID, req.SlotsFree)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, claimResultFrame{Type: agentprotocol.TypeClaimResult, Protocol: agentprotocol.Protocol,
			Claim: result.Claim, RetryAfterMS: result.RetryAfterMS})
		return
	}
	if isWriteFrame(wantType) {
		var req leaseRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid write frame")
			return
		}
		guard, ok := h.service.(WriteGuard)
		if !ok {
			writeError(w, agentprotocol.CodeInternal, "write frame is not enabled by this control service")
			return
		}
		if err := guard.GuardWrite(ctx, workerID, req.Lease); err != nil {
			h.fail(w, err)
			return
		}
		// The lease, owner, Run and terminal state passed the gate, but the
		// capability itself (billing/tool execution/compaction/terminal apply)
		// is not wired yet. Never report a fabricated success frame.
		writeError(w, agentprotocol.CodeInternal, "write capability is not implemented by this control service")
		return
	}
	var req leaseRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, agentprotocol.CodeInvalidFrame, "invalid control frame")
		return
	}
	switch wantType {
	case agentprotocol.TypeRenewRequest:
		result, err := h.service.Renew(ctx, workerID, req.Lease)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, renewResultFrame{Type: agentprotocol.TypeRenewResult, Protocol: agentprotocol.Protocol,
			LeaseExpiresAt: result.LeaseExpiresAt, CancelRequested: result.CancelRequested})
	case agentprotocol.TypeSnapshotRequest:
		result, err := h.service.Snapshot(ctx, workerID, req.Lease)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, snapshotResultFrame{Type: agentprotocol.TypeSnapshotResult, Protocol: agentprotocol.Protocol,
			Snapshot: result.Snapshot})
	case agentprotocol.TypeCancelRequest:
		result, err := h.service.Cancel(ctx, workerID, req.Lease, req.Reason)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, cancelResultFrame{Type: agentprotocol.TypeCancelResult, Protocol: agentprotocol.Protocol,
			Status: result.Status})
	default:
		writeError(w, agentprotocol.CodeInvalidFrame, "unsupported control frame")
	}
}

var _ = fmt.Sprintf
