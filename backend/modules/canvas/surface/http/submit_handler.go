package http

import (
	"errors"
	"net/http"
	"strings"

	taskapi "bashart/backend/capability/task/api"
	fsubmission "bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
)

// SubmitRequest is the wire body of POST /api/canvases/{id}/submissions.
// The canvas submission view supplies everything else: the client only names
// the target node and its idempotency key.
type SubmitRequest struct {
	NodeID         string `json:"nodeId"`
	IdempotencyKey string `json:"idempotencyKey"`
	ClientID       string `json:"clientId,omitempty"`
}

// SubmitDeps is the submit adapter's dependency statement. It reaches the task
// capability contract directly (handler → task → generation): canvas declares
// no TaskSubmitter port. TaskPrincipal is the composition root's principal
// cast so task-subject minting stays outside the domain.
type SubmitDeps struct {
	Submission    api.Submission
	Tasks         taskapi.ControlPlane
	Principal     func(r *http.Request) (api.Principal, error)
	TaskPrincipal func(api.Principal) taskapi.Principal
}

// SubmitHandler serves POST /api/canvases/{id}/submissions. It is mounted by
// the full composition root, which is the only place that owns both canvas and
// task. It only maps the canvas submission view onto the generic task
// Submission; pricing, authorization, idempotency and execution stay in task.
type SubmitHandler struct {
	submission    api.Submission
	tasks         taskapi.ControlPlane
	principal     func(r *http.Request) (api.Principal, error)
	taskPrincipal func(api.Principal) taskapi.Principal
}

// NewSubmitHandler validates the submit adapter dependencies (fail-closed).
func NewSubmitHandler(deps SubmitDeps) (*SubmitHandler, error) {
	if deps.Submission == nil || deps.Tasks == nil || deps.Principal == nil || deps.TaskPrincipal == nil {
		return nil, errors.New("canvas/http: Submission, Tasks, Principal and TaskPrincipal are required")
	}
	return &SubmitHandler{
		submission:    deps.Submission,
		tasks:         deps.Tasks,
		principal:     deps.Principal,
		taskPrincipal: deps.TaskPrincipal,
	}, nil
}

// ServeHTTP handles one submission request.
func (s *SubmitHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "canvas.method", string(api.ReasonNotSupported), "method not allowed")
		return
	}
	principal, err := s.principal(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "canvas.unauthenticated", string(api.ReasonUnauthorized), "authentication is required")
		return
	}
	canvasID := strings.TrimSpace(r.PathValue("id"))
	if canvasID == "" {
		writeError(w, http.StatusNotFound, "canvas.route", string(api.ReasonEntityDeleted), "not found")
		return
	}
	var request SubmitRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "invalid request body")
		return
	}
	request.NodeID = strings.TrimSpace(request.NodeID)
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	if request.NodeID == "" || request.IdempotencyKey == "" {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "nodeId and idempotencyKey are required")
		return
	}
	view, err := s.submission.View(r.Context(), principal, canvasID, request.NodeID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	submission := taskapi.Submission{
		Target:         taskapi.Target{Kind: api.TargetCanvas, ID: canvasID},
		ConsumerKind:   "canvas",
		Application:    "canvas",
		BusinessRef:    view.BusinessRef,
		IdempotencyKey: request.IdempotencyKey,
		ClientID:       strings.TrimSpace(request.ClientID),
		Intent: taskapi.Intent{
			Capability: view.Capability,
			Model:      view.Model,
			Prompt:     view.Prompt,
			References: assetReferences(view.Snapshot.Refs),
			Options:    view.Options,
		},
		Snapshot: &view.Snapshot,
	}
	handle, err := s.tasks.SubmitForPrincipal(r.Context(), s.taskPrincipal(principal), submission)
	if err != nil {
		writeTaskFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, handle)
}

// assetReferences projects the frozen snapshot's asset-backed refs onto the
// task intent's generic reference list. Text refs carry no asset id and stay
// in the snapshot content/parts (task references name media resources only).
func assetReferences(refs []fsubmission.Ref) []taskapi.Reference {
	out := make([]taskapi.Reference, 0, len(refs))
	for _, ref := range refs {
		assetID := strings.TrimSpace(ref.Media.AssetID)
		if assetID == "" {
			continue
		}
		out = append(out, taskapi.Reference{ResourceID: assetID, Kind: string(ref.Kind), Role: ref.Role})
	}
	return out
}

func writeTaskFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, taskapi.ErrInvalid):
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), err.Error())
	case errors.Is(err, taskapi.ErrDenied):
		writeError(w, http.StatusForbidden, "canvas.unauthorized", string(api.ReasonUnauthorized), "task submission denied")
	case errors.Is(err, taskapi.ErrFingerprintMismatch), errors.Is(err, taskapi.ErrConflict),
		errors.Is(err, taskapi.ErrChargeLimitExceeded), errors.Is(err, taskapi.ErrActiveTaskLimitExceeded):
		writeError(w, http.StatusConflict, "canvas.conflict", string(api.ReasonConflict), err.Error())
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"code":    "canvas.task_unavailable",
			"message": "task submission is temporarily unavailable",
		})
	}
}

// compile-time assertion that the adapter is an http.Handler.
var _ http.Handler = (*SubmitHandler)(nil)
