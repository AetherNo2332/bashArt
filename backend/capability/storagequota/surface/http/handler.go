// Package http is the HTTP surface of capability/storagequota: the user-facing
// grant/status read axis and the administrator storage-grant admin axis. Every
// request resolves its caller or admin actor before any capability method is
// called; the surface projects api DTOs onto wire JSON and maps classified
// errors to statuses through foundation/errclass. This package does not import
// assets, payment, account or admin implementations.
package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

// maxRequestBody caps one grant issuance / revocation request body: no
// uploads are handled on this surface.
const maxRequestBody = 16 << 10

// Ports is the narrow capability surface the HTTP layer consumes.
type Ports interface {
	Status(ctx context.Context, userID string) (api.QuotaStatus, error)
	ListMyGrants(ctx context.Context, userID string) ([]api.StorageGrant, error)
	StorageOverview(ctx context.Context, userID string) (api.AdminStorageOverview, error)
	IssueGrant(ctx context.Context, req api.IssueGrantRequest) (api.StorageGrant, error)
	RevokeGrant(ctx context.Context, userID, grantID, revokedBy, reason string) error
	GetPolicy(ctx context.Context) (api.StorageQuotaPolicy, int64, error)
	SavePolicy(ctx context.Context, actorID string, policy api.StorageQuotaPolicy, expectedRevision int64) (int64, error)
	ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps freezes the surface inputs. UserID resolves the caller's own identity
// for the user axis; AdminActor resolves the administrator identity for the
// admin axis.
type Deps struct {
	Ports      Ports
	UserID     func(*http.Request) (string, bool)
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the /storage-quota routes.
type Handler struct {
	ports      Ports
	userID     func(*http.Request) (string, bool)
	adminActor func(*http.Request) (string, error)
}

// New validates the ports and the two authorizers.
func New(deps Deps) (*Handler, error) {
	if deps.Ports == nil || deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("storagequota/http: Ports, UserID and AdminActor are required")
	}
	return &Handler{ports: deps.Ports, userID: deps.UserID, adminActor: deps.AdminActor}, nil
}

// ServeHTTP dispatches the storage-quota routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	segments := strings.Split(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/"), "/")

	// User axis.
	if len(segments) == 2 && segments[0] == "storage-quota" {
		switch segments[1] {
		case "grants":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, "GET")
				return
			}
			h.listMyGrants(w, r)
			return
		case "status":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, "GET")
				return
			}
			h.status(w, r)
			return
		}
	}

	// Admin axis: /storage-quota/admin/users/{userID}/...
	if len(segments) >= 5 && segments[0] == "storage-quota" &&
		segments[1] == "admin" && segments[2] == "users" {
		userID := segments[3]
		switch {
		case segments[4] == "storage" && len(segments) == 5:
			if r.Method != http.MethodGet {
				methodNotAllowed(w, "GET")
				return
			}
			h.overview(w, r, userID)
			return
		case segments[4] == "storage-grants" && len(segments) == 5:
			if r.Method != http.MethodPost {
				methodNotAllowed(w, "POST")
				return
			}
			h.issueGrant(w, r, userID)
			return
		case segments[4] == "storage-grants" && len(segments) == 7 && segments[6] == "revoke":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, "POST")
				return
			}
			h.revokeGrant(w, r, userID, segments[5])
			return
		}
	}

	// Admin policy axis: /storage-quota/admin/policy (GET / PUT) and
	// /storage-quota/admin/policy/reset (POST).
	if len(segments) == 3 && segments[0] == "storage-quota" &&
		segments[1] == "admin" && segments[2] == "policy" {
		switch r.Method {
		case http.MethodGet:
			h.getPolicy(w, r)
			return
		case http.MethodPut:
			h.putPolicy(w, r)
			return
		default:
			methodNotAllowed(w, "GET, PUT")
			return
		}
	}
	if len(segments) == 4 && segments[0] == "storage-quota" &&
		segments[1] == "admin" && segments[2] == "policy" && segments[3] == "reset" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		h.resetPolicy(w, r)
		return
	}

	writeError(w, http.StatusNotFound, "storagequota.not_found", "route not found")
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, ok := h.userID(r)
	if !ok || strings.TrimSpace(userID) == "" {
		writeError(w, http.StatusUnauthorized, "storagequota.unauthenticated", "authentication is required")
		return "", false
	}
	return userID, true
}

func (h *Handler) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	// Authentication precedes authorization: an anonymous caller is 401 even on
	// the admin axis; a signed-in non-administrator is 403.
	if _, ok := h.caller(w, r); !ok {
		return "", false
	}
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "storagequota.forbidden", "administrator authorization is required")
		return "", false
	}
	return actor, true
}

func (h *Handler) listMyGrants(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.caller(w, r)
	if !ok {
		return
	}
	grants, err := h.ports.ListMyGrants(r.Context(), userID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": grantsWire(grants)})
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.caller(w, r)
	if !ok {
		return
	}
	st, err := h.ports.Status(r.Context(), userID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, statusWire(st))
}

func (h *Handler) overview(w http.ResponseWriter, r *http.Request, userID string) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	overview, err := h.ports.StorageOverview(r.Context(), userID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overviewWire(overview))
}

func (h *Handler) issueGrant(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Source         string `json:"source"`
		PaymentOrderID string `json:"payment_order_id"`
		ProductID      string `json:"product_id"`
		ProductName    string `json:"product_name"`
		Bytes          int64  `json:"bytes"`
		DurationDays   int64  `json:"duration_days"`
		Note           string `json:"note"`
		ReferenceKey   string `json:"reference_key"`
	}
	if !decode(w, r, &body) {
		return
	}
	grant, err := h.ports.IssueGrant(r.Context(), api.IssueGrantRequest{
		UserID:         userID,
		Source:         body.Source,
		PaymentOrderID: body.PaymentOrderID,
		ProductID:      body.ProductID,
		ProductName:    body.ProductName,
		Bytes:          body.Bytes,
		DurationDays:   body.DurationDays,
		Note:           body.Note,
		ReferenceKey:   body.ReferenceKey,
		CreatedBy:      actor,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, grantWire(grant))
}

func (h *Handler) revokeGrant(w http.ResponseWriter, r *http.Request, userID, grantID string) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Reason) == "" {
		writeError(w, http.StatusBadRequest, "storagequota.reason_required", "revocation reason is required")
		return
	}
	if err := h.ports.RevokeGrant(r.Context(), userID, grantID, actor, strings.TrimSpace(body.Reason)); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (h *Handler) getPolicy(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	policy, revision, err := h.ports.GetPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": policyWire(policy), "revision": revision})
}

func (h *Handler) putPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Policy           api.StorageQuotaPolicy `json:"policy"`
		ExpectedRevision int64                   `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	revision, err := h.ports.SavePolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	policy, _, err := h.ports.GetPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": policyWire(policy), "revision": revision})
}

func (h *Handler) resetPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decodeOptional(w, r, &body) {
		return
	}
	revision, err := h.ports.ResetPolicy(r.Context(), actor, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	policy, _, err := h.ports.GetPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": policyWire(policy), "revision": revision})
}

// ---------- wire projections ----------

func statusWire(st api.QuotaStatus) map[string]any {
	return map[string]any{
		"user_id":             st.UserID,
		"used_bytes":         st.UsedBytes,
		"reserved_bytes":     st.ReservedBytes,
		"effective_bytes":     st.EffectiveBytes,
		"base_bytes":         st.BaseBytes,
		"daily_used_bytes":   st.DailyUsedBytes,
		"daily_budget_bytes": st.DailyBudgetBytes,
		"over_limit_since":   formatTime(st.OverLimitSince),
		"over_limit":         st.OverLimit,
		"grace_expired":      st.GraceExpired,
		"read_only":          st.ReadOnly,
	}
}

func overviewWire(o api.AdminStorageOverview) map[string]any {
	return map[string]any{
		"user_id":          o.UserID,
		"used_bytes":       o.UsedBytes,
		"reserved_bytes":   o.ReservedBytes,
		"effective_bytes":  o.EffectiveBytes,
		"base_bytes":       o.BaseBytes,
		"over_limit":       o.OverLimit,
		"over_limit_since": formatTime(o.OverLimitSince),
		"grace_expired":    o.GraceExpired,
		"read_only":        o.ReadOnly,
		"purchased_bytes":  o.PurchasedBytes,
		"next_expires_at":  formatTime(o.NextExpiresAt),
		"grants":           grantsWire(o.Grants),
	}
}

func policyWire(p api.StorageQuotaPolicy) map[string]any {
	return map[string]any{
		"default_base_bytes": p.DefaultBaseBytes,
		"grace_period_days": p.GracePeriodDays,
		"daily_upload_bytes": p.DailyUploadBytes,
		"max_upload_bytes":   p.MaxUploadBytes,
		"max_user_bytes":     p.MaxUserBytes,
		"plans":              plansWire(p.Plans),
		"overrides":          overridesWire(p.Overrides),
	}
}

func plansWire(plans []api.PlanCapacity) []map[string]any {
	out := make([]map[string]any, 0, len(plans))
	for _, plan := range plans {
		out = append(out, map[string]any{
			"plan_code":  plan.PlanCode,
			"base_bytes": plan.BaseBytes,
		})
	}
	return out
}

func overridesWire(overrides []api.UserCapacityOverride) []map[string]any {
	out := make([]map[string]any, 0, len(overrides))
	for _, override := range overrides {
		entry := map[string]any{"user_id": override.UserID}
		if override.BaseBytes != nil {
			entry["base_bytes"] = *override.BaseBytes
		}
		if override.MaxBytes != nil {
			entry["max_bytes"] = *override.MaxBytes
		}
		out = append(out, entry)
	}
	return out
}

func grantsWire(grants []api.StorageGrant) []map[string]any {
	out := make([]map[string]any, 0, len(grants))
	for _, g := range grants {
		out = append(out, grantWire(g))
	}
	return out
}

func grantWire(g api.StorageGrant) map[string]any {
	return map[string]any{
		"id":              g.ID,
		"user_id":         g.UserID,
		"source":          g.Source,
		"payment_order_id": g.PaymentOrderID,
		"product_id":      g.ProductID,
		"product_name":    g.ProductName,
		"bytes":           g.Bytes,
		"duration_days":   g.DurationDays,
		"starts_at":       formatTime(g.StartsAt),
		"expires_at":      formatTime(g.ExpiresAt),
		"revoked_at":      formatTime(g.RevokedAt),
		"revoked_by":      g.RevokedBy,
		"revoke_reason":   g.RevokeReason,
		"reference_key":   g.ReferenceKey,
		"note":            g.Note,
		"created_by":      g.CreatedBy,
		"created_at":      formatTime(g.CreatedAt),
	}
}

func formatTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// ---------- error mapping ----------

func writeClassified(w http.ResponseWriter, err error) {
	class := errclass.ClassOf(err)
	status := class.HTTPStatus()
	code := httpx.ClassifiedCode(err, "storagequota.internal")
	message := "request failed"
	if ce, ok := errclass.Classify(err); ok && ce.Message != "" {
		message = ce.Message
	}
	writeError(w, status, code, message)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxRequestBody); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "storagequota.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "storagequota.json", "invalid JSON body")
		return false
	}
	return true
}

// decodeOptional decodes an optional body: an empty body (io.EOF) leaves the
// target at its zero value and counts as success.
func decodeOptional(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxRequestBody); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "storagequota.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "storagequota.json", "invalid JSON body")
		return false
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "storagequota.method", "method not allowed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
