// Package http is the user-facing HTTP surface of capability/task. It projects
// the owner-scoped task listing, snapshot read, run-log read, local provider
// fact view and control gates (cancel and retry) onto wire JSON and maps the
// capability's classified errors to statuses. It owns no task rule: ownership,
// state transitions, the retry ceiling, billing evidence and log pagination
// all stay in capability/task.
//
// Every route is auth-first: the caller is always the live session resolved by
// the injected UserID port (401 when absent), never a body or query field.
// Ownership is enforced by the capability; a foreign, missing or unreadable
// task answers the same not-found response on the detail read, so the surface
// never discloses existence.
package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/task"
	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const maxJSONBody = 1 << 20

// BasePath is the mount prefix of the user-facing task routes. Mount the same
// handler at BasePath and BasePath+"/" (Go ServeMux exact path and subtree):
//
//	GET  /api/tasks              owner-scoped filtered, paged listing
//	GET  /api/tasks/{id}         unified task snapshot (owner only)
//	GET  /api/tasks/{id}/logs    owner-scoped paged run log (newest first)
//	GET  /api/tasks/{id}/provider-query  read-only local provider facts (no upstream request)
//	POST /api/tasks/{id}/cancel  authorized cancellation, optional {"reason": "..."}
//	POST /api/tasks/{id}/retry   authorized retry gate (no state mutation)
//	POST /api/tasks/{id}/recover-media  owner self-service resave of a produced
//	media that failed to persist (no billing decision, no regeneration)
const BasePath = "/api/tasks"

// adminTasksPath is the administrator read route. It is mounted by assembly
// on the same handler; unlike BasePath it is actor-gated and user_id-filtered.
const adminTasksPath = "/admin/tasks"

// adminPolicyPath and adminPolicyResetPath are the administrator policy routes
// (GET/PUT the task runtime policy and POST restore defaults). They share the
// same handler and the same auth-first admin gate as /admin/tasks.
const (
	adminPolicyPath      = "/admin/policy"
	adminPolicyResetPath = "/admin/policy/reset"
)

// adminRecoverBatchPath and adminRecoverSegment are the administrator recovery
// write routes: one terminal task re-run (/admin/tasks/{id}/recover), or a
// partial-success batch (/admin/tasks/recover-batch).
const (
	adminRecoverBatchPath     = "/admin/tasks/recover-batch"
	adminRecoverSegment       = "recover"
	adminRecoverURLSegment    = "recover-url"
	adminQueryUpstreamSegment = "query-upstream"
)

// adminOverviewSegments are the platform-wide read routes mounted under the
// /admin/tasks subtree: status buckets (/admin/tasks/counts) and the
// non-terminal snapshot page (/admin/tasks/queue). They are global, unlike the
// per-user list served by the exact /admin/tasks route.
const (
	adminOverviewCountsSegment = "counts"
	adminOverviewQueueSegment  = "queue"
)

// Tasks is the task capability contract the surface projects. *task.Module
// implements it; the surface never reaches a store or a state rule directly.
type Tasks interface {
	ListTasks(ctx context.Context, principal api.Principal, query api.TaskListQuery) (api.TaskListPage, error)
	Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error)
	TaskLogs(ctx context.Context, principal api.Principal, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error)
	ProviderQuery(ctx context.Context, principal api.Principal, taskID string) (api.ProviderQuery, error)
	CancelTask(ctx context.Context, principal api.Principal, taskID, reason string) (api.Handle, error)
	RetryTask(ctx context.Context, principal api.Principal, taskID string) (api.RetryAuthorization, error)
	RescueMedia(ctx context.Context, principal api.Principal, taskID string) (api.TaskRescueResult, error)
}

// Compile-time wiring check: the task capability module is the direct service
// for this surface; assembly needs no translator.
var _ Tasks = (*task.Module)(nil)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Tasks Tasks
	// UserID resolves the live session caller from the request (session cookie
	// or bearer token). It is required: a nil port fails closed in New and an
	// unresolved caller is 401 before any capability call.
	UserID func(*http.Request) (string, bool)
	// AdminTasks is the administrator read axis over one user's tasks. It is
	// required and is reached only through the /admin/tasks branch.
	AdminTasks api.AdminUserTaskReader
	// AdminActor resolves the administrator identity from the request. It is
	// the only gate for /admin/tasks: an error or an empty actor is 403.
	AdminActor func(*http.Request) (string, error)
	// Policy is the administrator read/write port of the task runtime policy
	// document. A nil port fails closed on the /admin/policy routes instead of
	// serving a fabricated document.
	Policy api.TaskPolicyAdmin
	// Recovery is the administrator manual recovery write axis. A nil port
	// fails closed on the recovery routes instead of serving a fabricated result.
	Recovery api.MediaRecoveryAdmin
	// Overview is the platform-wide administrator read axis (status buckets and
	// the non-terminal snapshot). It is an optional port: a nil port fails
	// closed on the /admin/tasks/counts and /admin/tasks/queue routes instead
	// of serving a fabricated snapshot.
	Overview api.TaskAdminOverviewReader
}

// Handler serves the user-facing /api/tasks routes and the administrator
// /admin/tasks read route plus the /admin/policy, overview and recovery routes.
type Handler struct {
	tasks       Tasks
	userID      func(*http.Request) (string, bool)
	adminReader api.AdminUserTaskReader
	adminActor  func(*http.Request) (string, error)
	policy      api.TaskPolicyAdmin
	recovery    api.MediaRecoveryAdmin
	overview    api.TaskAdminOverviewReader
}

// New validates the surface dependencies.
func New(deps Deps) (*Handler, error) {
	if deps.Tasks == nil {
		return nil, errors.New("task/http: Deps.Tasks is required")
	}
	if deps.UserID == nil {
		return nil, errors.New("task/http: Deps.UserID is required")
	}
	if deps.AdminTasks == nil {
		return nil, errors.New("task/http: Deps.AdminTasks is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("task/http: Deps.AdminActor is required")
	}
	return &Handler{tasks: deps.Tasks, userID: deps.UserID, adminReader: deps.AdminTasks,
		adminActor: deps.AdminActor, policy: deps.Policy, recovery: deps.Recovery, overview: deps.Overview}, nil
}

// ServeHTTP routes the user-facing task endpoints. A trailing slash is ignored
// on every path; an unknown path or a task id with extra segments is 404.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The administrator read route is mounted on the same handler by the
	// assembly root. It is gated by the admin actor, not by the session UserID
	// port used by every /api/tasks route below.
	if r.URL.Path == adminTasksPath {
		h.adminTasks(w, r)
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path == adminPolicyPath {
		h.adminPolicy(w, r)
		return
	}
	if path == adminPolicyResetPath {
		h.adminPolicyReset(w, r)
		return
	}
	if path == adminRecoverBatchPath {
		h.adminRecoverBatch(w, r)
		return
	}
	if strings.HasPrefix(path, adminTasksPath+"/") {
		rest := strings.TrimPrefix(path, adminTasksPath+"/")
		parts := strings.Split(rest, "/")
		switch parts[0] {
		case adminOverviewCountsSegment:
			h.adminOverviewCounts(w, r)
			return
		case adminOverviewQueueSegment:
			h.adminOverviewQueue(w, r)
			return
		}
		if len(parts) == 2 && (parts[1] == adminRecoverSegment || parts[1] == adminRecoverURLSegment || parts[1] == adminQueryUpstreamSegment) {
			h.adminRecover(w, r, parts[0], parts[1])
			return
		}
		h.routeNotFound(w)
		return
	}
	if path == BasePath {
		h.serveList(w, r)
		return
	}
	if !strings.HasPrefix(path, BasePath+"/") {
		h.routeNotFound(w)
		return
	}
	rest := strings.TrimPrefix(path, BasePath+"/")
	parts := strings.Split(rest, "/")
	if strings.TrimSpace(parts[0]) == "" {
		h.routeNotFound(w)
		return
	}
	taskID := parts[0]
	switch len(parts) {
	case 1:
		h.serveDetail(w, r, taskID)
	case 2:
		switch parts[1] {
		case "logs":
			h.serveLogs(w, r, taskID)
		case "provider-query":
			h.serveProviderQuery(w, r, taskID)
		case "cancel":
			h.serveCancel(w, r, taskID)
		case "retry":
			h.serveRetry(w, r, taskID)
		case "recover-media":
			h.serveRescue(w, r, taskID)
		default:
			h.routeNotFound(w)
		}
	default:
		h.routeNotFound(w)
	}
}

// adminTasks serves the administrator read route. The admin actor gate runs
// first (403 before any capability call), then method, user_id and filter
// parsing. The surface never checks identity facts: it only reads task-owned
// rows through the injected reader and forwards invalid inputs as 400.
func (h *Handler) adminTasks(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "task.forbidden", "administrator access is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	values := r.URL.Query()
	userID := strings.TrimSpace(values.Get("user_id"))
	if userID == "" {
		writeError(w, http.StatusBadRequest, "task.invalid_request", "user_id is required")
		return
	}
	status := strings.TrimSpace(values.Get("status"))
	switch status {
	case "", "queued", "running", "succeeded", "failed", "canceled":
	default:
		writeError(w, http.StatusBadRequest, "task.invalid_request", "status is invalid")
		return
	}
	page, pageSize, ok := httpx.ParsePageParams(values.Get("page"), values.Get("page_size"), 0, 0)
	if !ok {
		writeError(w, http.StatusBadRequest, "task.invalid_request", "page and page_size must be integers")
		return
	}
	if page < 0 || pageSize < 0 || pageSize > api.MaxTaskPageSize {
		writeError(w, http.StatusBadRequest, "task.invalid_request", "page or page_size is out of range")
		return
	}
	result, err := h.adminReader.AdminUserTasks(r.Context(), userID, api.AdminTaskQuery{
		Status: status, Page: page, PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// adminOverviewCounts serves GET /admin/tasks/counts: the platform-wide status
// buckets of generation tasks. The admin actor gate runs first (403 before any
// capability call); the overview reader is optional and fails closed 503 when
// not wired. The response is the read-only AdminTaskCounts snapshot, no body or
// query parameter names an owner or widens the exclusion.
func (h *Handler) adminOverviewCounts(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "task.forbidden", "administrator access is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if !h.overviewReady(w) {
		return
	}
	counts, err := h.overview.TaskCounts(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

// adminOverviewQueue serves GET /admin/tasks/queue: one page of the global
// non-terminal (queued/running) task snapshot, oldest first. The admin gate
// precedes the method check and the optional-port check; pagination is parsed
// here and forwarded as AdminQueueQuery, with no owner or status filter.
func (h *Handler) adminOverviewQueue(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "task.forbidden", "administrator access is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if !h.overviewReady(w) {
		return
	}
	values := r.URL.Query()
	page, pageSize, ok := httpx.ParsePageParams(values.Get("page"), values.Get("page_size"), 0, 0)
	if !ok {
		writeError(w, http.StatusBadRequest, "task.invalid_request", "page and page_size must be integers")
		return
	}
	if page < 0 || pageSize < 0 || pageSize > api.MaxTaskPageSize {
		writeError(w, http.StatusBadRequest, "task.invalid_request", "page or page_size is out of range")
		return
	}
	result, err := h.overview.QueuedTasks(r.Context(), api.AdminQueueQuery{Page: page, PageSize: pageSize})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// overviewReady reports whether the overview read port is wired. A missing port
// fails closed as unavailable rather than serving a fabricated snapshot.
func (h *Handler) overviewReady(w http.ResponseWriter) bool {
	if h.overview == nil {
		writeClassified(w, api.ErrOverviewUnavailable)
		return false
	}
	return true
}

// adminPolicyActor enforces the auth-first admin gate shared by the
// /admin/policy routes: a resolvable session is required first (401), then the
// injected admin gate must release an actor id (403). The actor id comes from
// the gate, never from a request field or body.
func (h *Handler) adminPolicyActor(w http.ResponseWriter, r *http.Request) (string, bool) {
	if _, ok := h.authenticate(w, r); !ok {
		return "", false
	}
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "task.forbidden", "administrator access is required")
		return "", false
	}
	return actor, true
}

// adminPolicy serves GET/PUT on /admin/policy: GET returns the normalized
// policy document plus its revision (a missing row is the built-in default at
// revision 0, never 404) and PUT persists one document under CAS.
func (h *Handler) adminPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminPolicyActor(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.getAdminPolicy(w, r)
	case http.MethodPut:
		h.putAdminPolicy(w, r, actor)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// adminPolicyReset serves POST /admin/policy/reset: restore the built-in
// default policy under CAS. The body is optional; an absent expected_revision
// is 0.
func (h *Handler) adminPolicyReset(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminPolicyActor(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if !h.policyReady(w) {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	revision, err := h.policy.ResetTaskPolicy(r.Context(), actor, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	policy, _, err := h.policy.GetTaskPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
}

// getAdminPolicy returns the normalized policy document plus its revision. A
// missing row is the built-in default at revision 0, never a 404.
func (h *Handler) getAdminPolicy(w http.ResponseWriter, r *http.Request) {
	if !h.policyReady(w) {
		return
	}
	policy, revision, err := h.policy.GetTaskPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
}

// putAdminPolicy saves one policy document under CAS as the live
// administrator. Validation failures are 400 and a stale expected_revision is
// 409; the response projects the stored document with the new revision.
func (h *Handler) putAdminPolicy(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.policyReady(w) {
		return
	}
	var body struct {
		Policy           api.TaskPolicy `json:"policy"`
		ExpectedRevision int64          `json:"expected_revision"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	revision, err := h.policy.SaveTaskPolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	policy, _, err := h.policy.GetTaskPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
}

// policyReady reports whether the policy port is wired. A missing port fails
// closed as unavailable rather than serving a fabricated policy.
func (h *Handler) policyReady(w http.ResponseWriter) bool {
	if h.policy == nil {
		writeClassified(w, api.ErrPolicyStoreUnavailable)
		return false
	}
	return true
}

// recoveryReady reports whether the recovery write port is wired. A missing
// port fails closed as unavailable rather than serving a fabricated result.
func (h *Handler) recoveryReady(w http.ResponseWriter) bool {
	if h.recovery == nil {
		writeClassified(w, api.ErrRecoveryUnavailable)
		return false
	}
	return true
}

// adminRecover runs one administrator recovery action on a terminal task. The
// actor resolves from the shared auth-first admin gate; the body never names an
// actor. The task id comes from the path; the body carries only the decision,
// optional amount, reason and optional idempotency key. The recover-url segment
// additionally carries the pasted upstream source URL.
func (h *Handler) adminRecover(w http.ResponseWriter, r *http.Request, taskID, segment string) {
	actor, ok := h.adminPolicyActor(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if !h.recoveryReady(w) {
		return
	}
	switch segment {
	case adminRecoverURLSegment:
		var body api.MediaRecoverByURLRequest
		if !decodeJSON(w, r, &body) {
			return
		}
		body.TaskID = strings.TrimSpace(taskID)
		result, err := h.recovery.AdminRecoverMediaByURL(r.Context(), actor, body)
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	case adminQueryUpstreamSegment:
		var body api.MediaQueryUpstreamRequest
		if !decodeJSON(w, r, &body) {
			return
		}
		body.TaskID = strings.TrimSpace(taskID)
		result, err := h.recovery.AdminQueryUpstreamTask(r.Context(), actor, body)
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		var body struct {
			Decision           string `json:"decision"`
			AmountMicrocredits int64  `json:"amount_microcredits"`
			Reason             string `json:"reason"`
			IdempotencyKey     string `json:"idempotency_key"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		result, err := h.recovery.AdminRecoverMedia(r.Context(), actor, api.MediaRecoveryRequest{
			TaskID:             strings.TrimSpace(taskID),
			Decision:           body.Decision,
			AmountMicrocredits: body.AmountMicrocredits,
			Reason:             body.Reason,
			IdempotencyKey:     body.IdempotencyKey,
		})
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

// adminRecoverBatch runs one batch of recovery actions with partial success.
// The batch answers 200 with one receipt per item; a failing item never aborts
// the rest.
func (h *Handler) adminRecoverBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminPolicyActor(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if !h.recoveryReady(w) {
		return
	}
	var body api.MediaRecoveryBatchRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.recovery.RecoverMediaBatch(r.Context(), actor, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// adminPolicyWire pins the snake_case envelope the administrator web adapter
// consumes: {"policy": {...}, "revision": N}.
func adminPolicyWire(policy api.TaskPolicy, revision int64) map[string]any {
	return map[string]any{"policy": policy, "revision": revision}
}

// serveList returns one owner-scoped page of the caller's tasks. All filters
// and the pagination semantics are validated by the capability; the surface
// only parses the integer query fields and forwards the raw string filters.
func (h *Handler) serveList(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	values := r.URL.Query()
	page, pageSize, ok := parsePageQuery(w, r)
	if !ok {
		return
	}
	result, err := h.tasks.ListTasks(r.Context(), principal, api.TaskListQuery{
		Status:         values.Get("status"),
		CanvasID:       values.Get("canvas_id"),
		TargetKind:     values.Get("target_kind"),
		TargetID:       values.Get("target_id"),
		ConsumerKind:   values.Get("consumer_kind"),
		Type:           values.Get("type"),
		Capability:     values.Get("capability"),
		LogicalModelID: values.Get("logical_model_id"),
		Model:          values.Get("model"),
		Keyword:        values.Get("keyword"),
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// serveDetail returns the unified task snapshot. ErrNotFound and ErrDenied
// answer status 404 with one identical body: a caller cannot tell a missing
// task from a task it does not own.
func (h *Handler) serveDetail(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	snapshot, err := h.tasks.Snapshot(r.Context(), principal, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrDenied) {
			writeNotFound(w)
			return
		}
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// serveLogs returns one owner-scoped page of the task's durable run log. The
// capability normalizes pagination and verifies ownership; ErrNotFound and
// ErrDenied answer the same not-found body as the detail read so a caller
// cannot tell a missing task from a task it does not own.
func (h *Handler) serveLogs(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	page, pageSize, ok := parsePageQuery(w, r)
	if !ok {
		return
	}
	result, err := h.tasks.TaskLogs(r.Context(), principal, taskID, api.TaskLogQuery{Page: page, PageSize: pageSize})
	if err != nil {
		if errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrDenied) {
			writeNotFound(w)
			return
		}
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// serveProviderQuery returns the read-only provider fact view built from the
// durable task snapshot. It takes no body and no query parameter: the response
// is existing recorded facts (provider_request_id, provider_cancel_status, ...)
// and no upstream provider request is made.
func (h *Handler) serveProviderQuery(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	result, err := h.tasks.ProviderQuery(r.Context(), principal, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrDenied) {
			writeNotFound(w)
			return
		}
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// serveCancel forwards the authorized cancellation. The body is optional: an
// empty body is the same as {}, otherwise exactly {"reason": "..."}. The
// capability owns permission, idempotent replay and state-conflict semantics.
func (h *Handler) serveCancel(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	handle, err := h.tasks.CancelTask(r.Context(), principal, taskID, body.Reason)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, handle)
}

// serveRetry runs the authorized retry gate. It takes no body: the capability
// derives the requested charge from the task's durable authorized charge, so a
// caller can never raise the ceiling through the request.
func (h *Handler) serveRetry(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	result, err := h.tasks.RetryTask(r.Context(), principal, taskID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// serveRescue re-persists the already-produced media for one of the caller's own
// failed, result-persistence-failed tasks. It takes no body: the salvage source,
// eligibility and attempt gate all come from the durable task facts.
func (h *Handler) serveRescue(w http.ResponseWriter, r *http.Request, taskID string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	result, err := h.tasks.RescueMedia(r.Context(), principal, taskID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// authenticate resolves the live session caller. The capability principal is
// built only from that resolved session: OwnerKind is always user and no
// request field can name or widen the owner.
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (api.Principal, bool) {
	userID, ok := h.userID(r)
	userID = strings.TrimSpace(userID)
	if !ok || userID == "" {
		writeError(w, http.StatusUnauthorized, "task.unauthenticated", "authentication is required")
		return api.Principal{}, false
	}
	return api.Principal{UserID: userID, OwnerKind: "user"}, true
}

// decodeJSON accepts one required bounded JSON object with no unknown fields
// and no trailing data.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.DecodeJSON(w, r, dst, maxJSONBody); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "task.body_too_large", "request body is too large")
			return false
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "task.body", "request body must contain a single JSON object")
			return false
		}
		writeError(w, http.StatusBadRequest, "task.body", "request body is not valid JSON")
		return false
	}
	return true
}

// decodeOptionalJSON accepts an empty body as the zero value, otherwise one
// bounded JSON object with no unknown fields and no trailing data.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.DecodeJSON(w, r, dst, maxJSONBody); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "task.body_too_large", "request body is too large")
			return false
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "task.body", "request body must contain a single JSON object")
			return false
		}
		writeError(w, http.StatusBadRequest, "task.body", "request body is not valid JSON")
		return false
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "task.method", "method not allowed")
}

// parsePageQuery parses the shared page/page_size query pair. Omitted values
// stay zero so the capability applies its single default rule; only a
// non-integer value is rejected here, before the service is called.
func parsePageQuery(w http.ResponseWriter, r *http.Request) (page, pageSize int, ok bool) {
	values := r.URL.Query()
	page, pageSize, valid := httpx.ParsePageParams(values.Get("page"), values.Get("page_size"), 0, 0)
	if valid {
		return page, pageSize, true
	}
	if raw := strings.TrimSpace(values.Get("page")); raw != "" {
		if _, err := strconv.Atoi(raw); err != nil {
			writeError(w, http.StatusBadRequest, "task.page", "page must be an integer")
			return 0, 0, false
		}
	}
	// The only remaining non-integer field is page_size (or a blank page
	// paired with a non-integer page_size).
	writeError(w, http.StatusBadRequest, "task.page_size", "page_size must be an integer")
	return 0, 0, false
}

func (h *Handler) routeNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "task.route", "unknown task route")
}

func writeNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "task.not_found", "task was not found")
}

func writeClassified(w http.ResponseWriter, err error) {
	status, code, message := classify(err)
	writeError(w, status, code, message)
}

// classify maps the task capability's classified sentinels to stable HTTP
// outcomes. It matches with errors.Is only and never parses driver or error
// text; an unrecognised failure stays an internal error. Messages are generic
// so no durability detail or foreign identity leaks through the wire.
func classify(err error) (int, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalid):
		return http.StatusBadRequest, "task.invalid", "task request is invalid"
	case errors.Is(err, api.ErrDenied):
		return http.StatusForbidden, "task.forbidden", "task action is not permitted"
	case errors.Is(err, api.ErrNotFound):
		return http.StatusNotFound, "task.not_found", "task was not found"
	case errors.Is(err, api.ErrConflict):
		return http.StatusConflict, "task.conflict", "task state does not allow this action"
	case errors.Is(err, api.ErrFingerprintMismatch):
		return http.StatusConflict, "task.fingerprint_mismatch", "task idempotency key was used with a different request"
	case errors.Is(err, api.ErrChargeLimitExceeded):
		return http.StatusConflict, "task.charge_limit_exceeded", "task charge exceeds the authorized limit"
	case errors.Is(err, api.ErrInsufficientCredits):
		return http.StatusForbidden, "task.insufficient_credits", "account balance is insufficient"
	case errors.Is(err, api.ErrActiveTaskLimitExceeded):
		return http.StatusConflict, "task.active_task_limit_exceeded", "too many tasks are queued or running for this account"
	case errors.Is(err, api.ErrRetryCapUnavailable):
		return http.StatusConflict, "task.retry_cap_unavailable", "retry is not available for this task"
	case errors.Is(err, api.ErrMediaRecoveryRefunded):
		return http.StatusConflict, "task.media_recovery_refunded", "refunded task must be recovered through the administrator recovery axis with an explicit billing decision"
	case errors.Is(err, api.ErrRecoveryInvalidRequest):
		return http.StatusBadRequest, "task.invalid_request", "recovery request is invalid"
	case errors.Is(err, api.ErrRecoveryStateConflict):
		return http.StatusConflict, "task.recovery_state_conflict", "task state does not allow recovery"
	case errors.Is(err, api.ErrRecoveryIdempotencyConflict):
		return http.StatusConflict, "task.recovery_idempotency_conflict", "recovery idempotency key was used with a different request"
	case errors.Is(err, api.ErrRecoveryUnavailable):
		return http.StatusServiceUnavailable, "task.recovery_unavailable", "recovery dependency is unavailable"
	case errors.Is(err, api.ErrBillingUnavailable):
		return http.StatusServiceUnavailable, "task.billing_unavailable", "task billing evidence is unavailable"
	case errors.Is(err, api.ErrInvalidPolicy):
		return http.StatusBadRequest, "task.invalid_policy", "task policy is invalid"
	case errors.Is(err, api.ErrRevisionConflict), errclass.Is(err, errclass.ClassConflict):
		return http.StatusConflict, "task.revision_conflict", "task policy revision conflict"
	case errors.Is(err, api.ErrPolicyStoreUnavailable):
		return http.StatusServiceUnavailable, "task.unavailable", "task policy store is unavailable"
	case errors.Is(err, api.ErrOverviewUnavailable):
		return http.StatusServiceUnavailable, "task.unavailable", "task overview is unavailable"
	case errclass.Is(err, errclass.ClassUnavailable):
		return http.StatusServiceUnavailable, "task.unavailable", "task store is unavailable"
	default:
		return http.StatusInternalServerError, "task.internal", "task request failed"
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
