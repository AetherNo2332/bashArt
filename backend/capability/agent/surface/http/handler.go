package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"strings"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
)

// Deps is the management HTTP surface dependency statement.
type Deps struct {
	Send          *SendService
	Store         *store.S
	ResolveCaller func(*nethttp.Request) (dto.Caller, error)
}

// Handler is the minimal real management surface for the agent capability:
// first/continuation send, run read, approval decision and cancellation.
type Handler struct {
	send    *SendService
	store   *store.S
	resolve func(*nethttp.Request) (dto.Caller, error)
}

func New(deps Deps) (*Handler, error) {
	if deps.Send == nil || deps.Store == nil || deps.ResolveCaller == nil {
		return nil, errors.New("agent/http: Send, Store and ResolveCaller are required")
	}
	return &Handler{send: deps.Send, store: deps.Store, resolve: deps.ResolveCaller}, nil
}

func (h *Handler) Register(mux *nethttp.ServeMux) { mux.Handle("/agent/", h) }

func writeJSON(w nethttp.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w nethttp.ResponseWriter, status int, reason string) {
	writeJSON(w, status, map[string]any{"error": reason})
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, agentapi.ErrInvalid):
		return nethttp.StatusBadRequest
	case errors.Is(err, agentapi.ErrDenied), errors.Is(err, store.ErrOwnerInactive):
		return nethttp.StatusForbidden
	case errors.Is(err, agentapi.ErrNotFound):
		return nethttp.StatusNotFound
	case errors.Is(err, agentapi.ErrConflict), errors.Is(err, agentapi.ErrIdempotencyReuse),
		errors.Is(err, agentapi.ErrStaleRevision), errors.Is(err, agentapi.ErrQueuePaused),
		errors.Is(err, agentapi.ErrBudgetExhausted), errors.Is(err, agentapi.ErrDefinitionMismatch):
		return nethttp.StatusConflict
	case errors.Is(err, store.ErrApprovalExpired):
		return nethttp.StatusConflict
	case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrQueuePaused), errors.Is(err, store.ErrIdempotencyReuse):
		return nethttp.StatusConflict
	case errors.Is(err, store.ErrInvalid):
		return nethttp.StatusBadRequest
	case errors.Is(err, store.ErrNotFound):
		return nethttp.StatusNotFound
	}
	return nethttp.StatusInternalServerError
}

type sendWireRequest struct {
	Scope              dto.ScopeRef    `json:"scope"`
	SessionID          string          `json:"session_id,omitempty"`
	IdempotencyKey     string          `json:"idempotency_key"`
	Text               string          `json:"text"`
	Selections         []dto.Selection `json:"selections,omitempty"`
	ModelID            string          `json:"model_id,omitempty"`
	SkillIDs           []string        `json:"skill_ids,omitempty"`
	BudgetMicrocredits int64           `json:"budget_microcredits,omitempty"`
	QueueMode          string          `json:"queue_mode,omitempty"`
}

func (h *Handler) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, err := h.resolve(r)
	if err != nil || strings.TrimSpace(caller.UserID) == "" {
		writeErr(w, nethttp.StatusUnauthorized, "unauthenticated")
		return
	}
	path := r.URL.Path
	switch {
	case path == "/agent/conversations/messages" && r.Method == nethttp.MethodPost:
		h.sendMessage(w, r, caller)
	case strings.HasPrefix(path, "/agent/approvals/") && strings.HasSuffix(path, "/decide") && r.Method == nethttp.MethodPost:
		h.decideApproval(w, r, caller)
	case strings.HasPrefix(path, "/agent/runs/") && strings.HasSuffix(path, "/cancel") && r.Method == nethttp.MethodPost:
		h.cancelRun(w, r, caller)
	case strings.HasPrefix(path, "/agent/runs/") && strings.HasSuffix(path, "/events") && r.Method == nethttp.MethodGet:
		h.streamRunEvents(w, r, caller)
	case strings.HasPrefix(path, "/agent/runs/") && r.Method == nethttp.MethodGet:
		h.getRun(w, r, caller)
	case strings.HasPrefix(path, "/agent/sessions/") && strings.HasSuffix(path, "/runs") && r.Method == nethttp.MethodGet:
		h.listSessionRuns(w, r, caller)
	case h.serveSessionRoutes(w, r, caller):
	default:
		writeErr(w, nethttp.StatusNotFound, "not_found")
	}
}

func (h *Handler) sendMessage(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	var wire sendWireRequest
	if err := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<20)).Decode(&wire); err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_json")
		return
	}
	res, err := h.send.Send(r.Context(), dto.SendRequest{
		Caller: caller, Scope: wire.Scope, SessionID: wire.SessionID, IdempotencyKey: wire.IdempotencyKey,
		Text: wire.Text, Selections: wire.Selections, ModelID: wire.ModelID, SkillIDs: wire.SkillIDs,
		BudgetMicrocredits: wire.BudgetMicrocredits, QueueMode: wire.QueueMode,
	})
	if err != nil {
		writeErr(w, statusOf(err), "send_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, res)
}

func (h *Handler) decideApproval(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	path := strings.TrimPrefix(r.URL.Path, "/agent/approvals/")
	approvalID := strings.TrimSuffix(path, "/decide")
	if approvalID == "" || strings.Contains(approvalID, "/") {
		writeErr(w, nethttp.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Decision       string `json:"decision"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_json")
		return
	}
	if strings.TrimSpace(body.IdempotencyKey) == "" {
		body.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	if body.Decision != "approve" && body.Decision != "deny" || strings.TrimSpace(body.IdempotencyKey) == "" {
		writeErr(w, nethttp.StatusBadRequest, "invalid_decision")
		return
	}
	a, err := h.store.DecideApproval(r.Context(), caller.UserID, approvalID, body.Decision, body.IdempotencyKey)
	if err != nil {
		writeErr(w, statusOf(err), "approval_decision_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, approvalView(a))
}

func approvalView(a store.Approval) dto.ApprovalView {
	return dto.ApprovalView{ID: a.ID, RunID: a.RunID, ToolName: a.ToolName,
		CallID: a.OperationID, Status: a.Status, Summary: a.Summary,
		RequestedAt: a.RequestedAt, DecidedAt: a.DecidedAt}
}

func (h *Handler) getRun(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	runID := strings.TrimPrefix(r.URL.Path, "/agent/runs/")
	if runID == "" || strings.Contains(runID, "/") {
		writeErr(w, nethttp.StatusNotFound, "not_found")
		return
	}
	run, err := h.store.GetRun(r.Context(), caller.UserID, runID)
	if err != nil {
		writeErr(w, statusOf(err), "run_not_found")
		return
	}
	approvals, err := h.store.ListRunApprovals(r.Context(), caller.UserID, run.ID)
	if err != nil {
		writeErr(w, statusOf(err), "approval_read_failed")
		return
	}
	views := make([]dto.ApprovalView, 0, len(approvals))
	for _, a := range approvals {
		views = append(views, approvalView(a))
	}
	out := runDTO(run)
	writeJSON(w, nethttp.StatusOK, struct {
		Run       dto.Run            `json:"run"`
		Approvals []dto.ApprovalView `json:"approvals"`
	}{Run: out, Approvals: views})
}

func runDTO(run store.Run) dto.Run {
	out := dto.Run{
		ID: run.ID, SessionID: run.SessionID, Scope: dto.ScopeRef{Type: run.ScopeType, ID: run.ScopeID},
		Status: run.Status, Model: run.Model, BudgetMicrocredits: run.BudgetMicrocredits,
		LatestSeq: run.LatestSeq, EventCount: int(run.EventCount), CleanupPending: run.CleanupPending,
		CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt, StartedAt: run.StartedAt, CompletedAt: run.CompletedAt,
	}
	if run.ErrorCode != "" || run.ErrorMessage != "" {
		out.Error = &dto.RunError{Code: run.ErrorCode, Message: run.ErrorMessage, Retryable: run.ErrorRetryable}
	}
	if run.SkillIDsJSON != "" && run.SkillIDsJSON != "[]" {
		_ = json.Unmarshal([]byte(run.SkillIDsJSON), &out.SkillIDs)
	}
	return out
}

func (h *Handler) listSessionRuns(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	path := strings.TrimPrefix(r.URL.Path, "/agent/sessions/")
	sessionID := strings.TrimSuffix(path, "/runs")
	if sessionID == "" || strings.Contains(sessionID, "/") {
		writeErr(w, nethttp.StatusNotFound, "not_found")
		return
	}
	if _, err := h.store.GetSession(r.Context(), caller.UserID, sessionID); err != nil {
		writeErr(w, statusOf(err), "session_not_found")
		return
	}
	runs, err := h.store.ListSessionRuns(r.Context(), caller.UserID, sessionID, 50)
	if err != nil {
		writeErr(w, statusOf(err), "run_list_failed")
		return
	}
	page := dto.RunPage{Runs: make([]dto.Run, 0, len(runs))}
	for _, run := range runs {
		page.Runs = append(page.Runs, runDTO(run))
	}
	writeJSON(w, nethttp.StatusOK, page)
}

func (h *Handler) cancelRun(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	path := strings.TrimPrefix(r.URL.Path, "/agent/runs/")
	runID := strings.TrimSuffix(path, "/cancel")
	if runID == "" || strings.Contains(runID, "/") {
		writeErr(w, nethttp.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	if strings.TrimSpace(body.Reason) == "" {
		body.Reason = "canceled by user"
	}
	status, err := h.store.CancelRun(r.Context(), caller.UserID, runID, body.Reason)
	if err != nil {
		writeErr(w, statusOf(err), "cancel_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"run_id": runID, "status": status})
}
