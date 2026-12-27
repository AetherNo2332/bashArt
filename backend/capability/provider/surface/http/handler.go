// Package http is the administrator HTTP surface of capability/provider for the
// provider outbound policy document (api.KeyProviderPolicy): the upstream
// request timeout. It owns no provider rule: defaults, normalization, range
// validation, the CAS revision check and the persistence slice all stay in
// capability/provider/policy and the injected store.
//
// Every route is authorization-first: the caller is resolved by the injected
// AdminActor port, never by a body or query field, and an unresolvable actor is
// 403 before any policy port call. A missing policy port fails closed (503)
// instead of serving a fabricated document.
package http

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/capability/provider/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

// maxJSONBody caps one policy document body: this surface handles no uploads.
const maxJSONBody = 1 << 20

// AdminPolicyRoute is the administrator read/write route of the provider
// outbound policy document: GET returns {"policy", "revision"} and PUT persists
// one document under CAS. Mount it exactly (not as a subtree) on this handler.
const AdminPolicyRoute = "/provider/admin/policy"

// AdminPolicyResetRoute is the administrator restore-defaults route: POST
// restores the built-in default policy under CAS.
const AdminPolicyResetRoute = "/provider/admin/policy/reset"

// Deps is the surface's complete dependency statement.
type Deps struct {
	// Policy is the administrator read/write port of the provider outbound
	// policy document. A nil port fails closed on every route (503) instead of
	// serving a fabricated policy.
	Policy api.ProviderPolicyAdmin
	// AdminActor resolves the administrator identity from the request. It is
	// the only gate of these routes: an error or an empty actor is 403.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the two administrator policy routes.
type Handler struct {
	policy     api.ProviderPolicyAdmin
	adminActor func(*http.Request) (string, error)
}

// New validates the surface dependencies. A nil Policy is accepted so the
// routes can answer a classified 503 instead of panicking on a nil port.
func New(deps Deps) (*Handler, error) {
	if deps.AdminActor == nil {
		return nil, errors.New("provider/http: Deps.AdminActor is required")
	}
	return &Handler{policy: deps.Policy, adminActor: deps.AdminActor}, nil
}

// ServeHTTP routes the administrator provider-policy endpoints. Matching is by
// exact path (a trailing slash is ignored); any other path is 404.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch path {
	case AdminPolicyRoute:
		h.adminPolicy(w, r)
	case AdminPolicyResetRoute:
		h.adminPolicyReset(w, r)
	default:
		routeNotFound(w)
	}
}

// adminPolicy dispatches GET/PUT on AdminPolicyRoute. The admin gate runs
// before the method check, so an unauthorized caller never learns the allowed
// methods.
func (h *Handler) adminPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.getPolicy(w, r)
	case http.MethodPut:
		h.putPolicy(w, r, actor)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// adminPolicyReset serves POST on AdminPolicyResetRoute: restore the built-in
// default policy under CAS. The body is optional; an absent expected_revision
// is 0.
func (h *Handler) adminPolicyReset(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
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
	revision, err := h.policy.ResetPolicy(r.Context(), actor, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	h.writeStoredPolicy(w, r, revision)
}

// admin enforces the admin gate shared by both routes: the injected port must
// release an actor id. The actor id comes from the gate, never from a request
// field or body.
func (h *Handler) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, err := h.adminActor(r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "provider.forbidden", "administrator authorization is required")
		return "", false
	}
	return actor, true
}

// getPolicy returns the normalized policy document plus its revision. A missing
// row is the built-in default at revision 0, never a 404.
func (h *Handler) getPolicy(w http.ResponseWriter, r *http.Request) {
	if !h.policyReady(w) {
		return
	}
	policy, revision, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policyWire(policy, revision))
}

// putPolicy saves one policy document under CAS as the live administrator.
// Validation failures are 400 and a stale expected_revision is 409; the response
// projects the stored document with the new revision.
func (h *Handler) putPolicy(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.policyReady(w) {
		return
	}
	var body struct {
		Policy           api.ProviderPolicy `json:"policy"`
		ExpectedRevision int64              `json:"expected_revision"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	revision, err := h.policy.SavePolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	h.writeStoredPolicy(w, r, revision)
}

// writeStoredPolicy re-reads the persisted document and projects it with the
// revision the write returned, so the response always carries the normalized
// values the next read would return.
func (h *Handler) writeStoredPolicy(w http.ResponseWriter, r *http.Request, revision int64) {
	policy, _, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policyWire(policy, revision))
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

// policyWire pins the snake_case envelope the administrator web adapter
// consumes: {"policy": {...}, "revision": N}.
func policyWire(policy api.ProviderPolicy, revision int64) map[string]any {
	return map[string]any{"policy": policy, "revision": revision}
}

// decodeJSON accepts one required bounded JSON object with no unknown fields
// and no trailing data.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.DecodeJSON(w, r, dst, maxJSONBody); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "provider.body_too_large", "request body is too large")
			return false
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "provider.body", "request body must contain a single JSON object")
			return false
		}
		writeError(w, http.StatusBadRequest, "provider.body", "request body is not valid JSON")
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
			writeError(w, http.StatusRequestEntityTooLarge, "provider.body_too_large", "request body is too large")
			return false
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "provider.body", "request body must contain a single JSON object")
			return false
		}
		writeError(w, http.StatusBadRequest, "provider.body", "request body is not valid JSON")
		return false
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "provider.method", "method not allowed")
}

func routeNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "provider.route", "unknown provider route")
}

func writeClassified(w http.ResponseWriter, err error) {
	status, code, message := classify(err)
	writeError(w, status, code, message)
}

// classify maps the provider capability's classified sentinels and the error
// classes the injected policy store can raise to stable HTTP outcomes. It
// matches with errors.Is / errclass.Is only and never parses error text; an
// unrecognised failure stays an internal error. Messages are generic so no
// store or SQL detail leaks through the wire.
func classify(err error) (int, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalidPolicy):
		return http.StatusBadRequest, "provider.invalid_policy", "provider policy is invalid"
	case errors.Is(err, api.ErrPolicyStoreUnavailable):
		return http.StatusServiceUnavailable, "provider.unavailable", "provider policy store is unavailable"
	case errclass.Is(err, errclass.ClassConflict):
		// The CAS check belongs to the injected policysettings store; its
		// conflict class is forwarded as a provider revision conflict.
		return http.StatusConflict, "provider.revision_conflict", "provider policy revision conflict"
	case errclass.Is(err, errclass.ClassUnavailable):
		return http.StatusServiceUnavailable, "provider.unavailable", "provider policy store is unavailable"
	default:
		return http.StatusInternalServerError, "provider.internal", "provider request failed"
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
