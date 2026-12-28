// Package http is the administrative HTTP surface of capability/mail. Every
// request is authorized before any capability method is called; the surface
// projects api DTOs onto wire JSON and maps classified errors to statuses.
package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/httpx"
)

const (
	// maxRequestBody caps one admin config / test request: no uploads here.
	maxRequestBody = 16 << 10

	// testLimitPerWindow bounds one administrator's test mails per window.
	testLimitPerWindow = 10
	testWindow         = 10 * time.Minute
)

// Ports is the narrow capability surface the HTTP layer consumes.
type Ports interface {
	GetAdminConfig(ctx context.Context) (api.AdminConfig, error)
	UpdateAdminConfig(ctx context.Context, actorID string, req api.AdminConfigRequest) (api.AdminConfig, error)
	SendTestEmail(ctx context.Context, actorID, recipient string) error
	EmailLogs(ctx context.Context, query api.EmailLogQuery) (api.EmailLogPage, error)
}

// Deps is the surface dependency statement. Authorize rejects non-administrators.
// Now clocks the non-persisted test-mail rate window; it falls back to the
// process UTC clock inside New only, never per request.
type Deps struct {
	Ports     Ports
	Authorize func(context.Context, *http.Request) (string, error)
	Now       func() time.Time
}

// Handler serves the mail admin routes: config read/write, the test-mail action
// and the delivery-log read axis.
type Handler struct {
	ports     Ports
	authorize func(context.Context, *http.Request) (string, error)
	now       func() time.Time
	limiter   *limiter
}

// New validates the ports and the authorizer.
func New(deps Deps) (*Handler, error) {
	if deps.Ports == nil || deps.Authorize == nil {
		return nil, errors.New("mail/http: Ports and Authorize are required")
	}
	if deps.Now == nil {
		deps.Now = time.Now().UTC
	}
	return &Handler{ports: deps.Ports, authorize: deps.Authorize, now: deps.Now, limiter: newLimiter()}, nil
}

// ServeHTTP dispatches the mail admin routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "mail.forbidden", "administrator authorization is required")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/admin/settings/email" && r.Method == http.MethodGet:
		h.readConfig(w, r)
	case path == "/admin/settings/email" && r.Method == http.MethodPatch:
		h.updateConfig(w, r, actor)
	case path == "/admin/settings/email/test" && r.Method == http.MethodPost:
		h.sendTest(w, r, actor)
	case path == "/admin/email-logs" && r.Method == http.MethodGet:
		h.listLogs(w, r)
	case path == "/admin/settings/email" || path == "/admin/settings/email/test" || path == "/admin/email-logs":
		w.Header().Set("Allow", "GET, PATCH, POST")
		writeError(w, http.StatusMethodNotAllowed, "mail.method", "method not allowed")
	default:
		writeError(w, http.StatusNotFound, "mail.not_found", "not found")
	}
}

func (h *Handler) readConfig(w http.ResponseWriter, r *http.Request) {
	config, err := h.ports.GetAdminConfig(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectConfig(config))
}

func (h *Handler) updateConfig(w http.ResponseWriter, r *http.Request, actor string) {
	var req api.AdminConfigRequest
	if !decode(w, r, &req) {
		return
	}
	updated, err := h.ports.UpdateAdminConfig(r.Context(), actor, req)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectConfig(updated))
}

func (h *Handler) sendTest(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.limiter.allow(actor, h.now()) {
		writeError(w, http.StatusTooManyRequests, "mail.rate_limited", "too many test mails, try again later")
		return
	}
	var req api.SendTestEmailInput
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Recipient) == "" {
		writeError(w, http.StatusBadRequest, "mail.recipient", "recipient is required")
		return
	}
	if err := h.ports.SendTestEmail(r.Context(), actor, req.Recipient); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SendTestEmailResult{Sent: true})
}

func (h *Handler) listLogs(w http.ResponseWriter, r *http.Request) {
	query, err := logQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mail.query", err.Error())
		return
	}
	page, err := h.ports.EmailLogs(r.Context(), query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectLogs(page))
}

func logQuery(r *http.Request) (api.EmailLogQuery, error) {
	q := r.URL.Query()
	query := api.EmailLogQuery{
		Keyword:  strings.TrimSpace(q.Get("keyword")),
		Purpose:  strings.TrimSpace(q.Get("purpose")),
		Status:   strings.TrimSpace(q.Get("status")),
		Page:     httpx.ParseIntDefault(q.Get("page"), 1),
		PageSize: httpx.ParseIntDefault(q.Get("page_size"), 20),
	}
	if !isKnownStatus(query.Status) {
		return query, errors.New("status must be one of sent, failed, skipped")
	}
	if !isKnownPurpose(query.Purpose) {
		return query, errors.New("purpose must be one of login, change_email, reset_password, verify_email, test, email_changed, consumption_report")
	}
	if raw := strings.TrimSpace(q.Get("from")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return query, errors.New("from is not a valid RFC3339 timestamp")
		}
		query.From = parsed
	}
	if raw := strings.TrimSpace(q.Get("to")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return query, errors.New("to is not a valid RFC3339 timestamp")
		}
		query.To = parsed
	}
	return query, nil
}

// isKnownStatus reports whether status is empty (match all) or one of the closed
// delivery-status constants.
func isKnownStatus(status string) bool {
	switch status {
	case "", api.StatusSent, api.StatusFailed, api.StatusSkipped:
		return true
	}
	return false
}

// isKnownPurpose reports whether purpose is empty (match all) or one of the
// closed delivery-purpose constants.
func isKnownPurpose(purpose string) bool {
	switch purpose {
	case "", api.PurposeLogin, api.PurposeChangeEmail, api.PurposeResetPassword, api.PurposeVerifyEmail,
		api.PurposeTest, api.PurposeEmailChanged, api.PurposeConsumptionReport:
		return true
	}
	return false
}

// projectConfig normalizes the projection's audit timestamps to UTC before the
// surface encodes it: the wire reports RFC3339Nano UTC instants, the same shape
// the previous hand-written projection emitted.
func projectConfig(config api.AdminConfig) api.AdminConfig {
	config.CreatedAt = config.CreatedAt.UTC()
	config.UpdatedAt = config.UpdatedAt.UTC()
	return config
}

// projectLogs normalizes log row timestamps to UTC and keeps the logs slice
// non-nil so the page encodes as a JSON array. Last24h is carried verbatim
// (nil encodes as null, matching the previous projection).
func projectLogs(page api.EmailLogPage) api.EmailLogPage {
	if page.Logs == nil {
		page.Logs = []api.EmailLog{}
	}
	for i := range page.Logs {
		page.Logs[i].CreatedAt = page.Logs[i].CreatedAt.UTC()
	}
	return page
}

func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalid):
		writeError(w, http.StatusBadRequest, "mail.invalid", err.Error())
	case errors.Is(err, api.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "mail.unavailable", "mail service is unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "mail.internal", "mail request failed")
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxRequestBody); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "mail.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "mail.json", "invalid JSON body")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}

// limiter is the in-process per-actor test-mail rate guard. It is deliberately
// single-instance: a clustered rollout needs a shared KV/Redis counter (debt).
type limiter struct {
	mu    sync.Mutex
	hits  map[string][]time.Time
	window time.Duration
}

func newLimiter() *limiter {
	return &limiter{hits: map[string][]time.Time{}, window: testWindow}
}

func (l *limiter) allow(actor string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	kept := l.hits[actor][:0]
	for _, at := range l.hits[actor] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) >= testLimitPerWindow {
		l.hits[actor] = kept
		return false
	}
	kept = append(kept, now)
	l.hits[actor] = kept
	return true
}
