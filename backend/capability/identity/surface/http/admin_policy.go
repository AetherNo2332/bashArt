package http

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

// adminPolicyPrefix is the path root of the administrator identity-policy
// surface. It deliberately lives under /identity/ (not /admin/users/): the
// administrator directory routes treat any single segment after /admin/users/
// as an account id, so a policy path mounted there would be swallowed as {id}.
const adminPolicyPrefix = "/identity/admin/policy"

// adminPolicyRoutes dispatches GET/PUT /identity/admin/policy and
// POST /identity/admin/policy/reset. Authentication precedes authorization:
// an anonymous caller is 401 before the admin gate runs, and a signed-in
// non-administrator is 403. The actor id comes from the gate, never from a
// request field or body.
func (h *Handler) adminPolicyRoutes(w http.ResponseWriter, r *http.Request) {
	actorID, err := h.adminPolicyActor(r)
	if err != nil {
		writeClassified(w, err)
		return
	}

	switch {
	case r.URL.Path == adminPolicyPrefix:
		switch r.Method {
		case http.MethodGet:
			h.serve(w, r, http.MethodGet, h.getAdminPolicy)
		case http.MethodPut:
			h.serve(w, r, http.MethodPut, h.putAdminPolicy(actorID))
		default:
			methodNotAllowed(w, "GET, PUT")
		}
	case r.URL.Path == adminPolicyPrefix+"/reset":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		h.post(w, r, h.resetAdminPolicy(actorID))
	default:
		writeError(w, http.StatusNotFound, "identity.route", "unknown identity route")
	}
}

// adminPolicyActor enforces the auth-first admin gate: a resolvable session is
// required first (api.ErrUnauthenticated -> 401), then the injected admin gate
// must release an actor id (api.ErrDenied -> 403). The session comes from the
// same Bearer / cookie sources the admin gate accepts, so a Bearer-authenticated
// administrator is not rejected before authorization runs.
func (h *Handler) adminPolicyActor(r *http.Request) (string, error) {
	if _, err := h.adminPolicySession(r); err != nil {
		return "", err
	}
	actorID, err := h.authorize(r.Context(), r)
	if err != nil {
		if errclass.ClassOf(err) == errclass.ClassUnauthenticated {
			return "", fmt.Errorf("%w: %v", api.ErrUnauthenticated, err)
		}
		return "", fmt.Errorf("%w: administrator authorization is required", api.ErrDenied)
	}
	if strings.TrimSpace(actorID) == "" {
		return "", fmt.Errorf("%w: administrator authorization is required", api.ErrDenied)
	}
	return actorID, nil
}

// adminPolicySession resolves the caller's session for the authentication half
// of the admin gate. A Bearer token is tried first, then the session cookie; a
// missing or unresolvable session is api.ErrUnauthenticated.
func (h *Handler) adminPolicySession(r *http.Request) (api.Principal, error) {
	const bearer = "Bearer "
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
		if token := strings.TrimSpace(strings.TrimPrefix(header, bearer)); token != "" {
			if principal, err := h.issuer.ResolveSession(r.Context(), token); err == nil {
				return principal, nil
			}
		}
	}
	return h.principal(r)
}

// getAdminPolicy serves GET /identity/admin/policy. A missing row is the
// capability's default policy at revision 0, never a 404.
func (h *Handler) getAdminPolicy(w http.ResponseWriter, r *http.Request) error {
	policy, revision, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
	return nil
}

// putAdminPolicy serves PUT /identity/admin/policy: a CAS save whose actor is
// the gate-resolved administrator. The response echoes the persisted policy and
// the new revision.
func (h *Handler) putAdminPolicy(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Policy           api.IdentityPolicy `json:"policy"`
			ExpectedRevision int64              `json:"expected_revision"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return err
		}
		revision, err := h.policy.SavePolicy(r.Context(), actorID, body.Policy, body.ExpectedRevision)
		if err != nil {
			return err
		}
		policy, _, err := h.policy.GetPolicy(r.Context())
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
		return nil
	}
}

// resetAdminPolicy serves POST /identity/admin/policy/reset: restore the
// built-in default policy under CAS. The body is optional; an empty body means
// expected_revision 0.
func (h *Handler) resetAdminPolicy(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			ExpectedRevision int64 `json:"expected_revision"`
		}
		if err := decodeOptionalJSON(w, r, &body); err != nil {
			return err
		}
		revision, err := h.policy.ResetPolicy(r.Context(), actorID, body.ExpectedRevision)
		if err != nil {
			return err
		}
		policy, _, err := h.policy.GetPolicy(r.Context())
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, adminPolicyWire(policy, revision))
		return nil
	}
}

// adminPolicyWire pins the snake_case envelope the administrator web adapter
// consumes: {"policy": {...}, "revision": N}.
func adminPolicyWire(policy api.IdentityPolicy, revision int64) map[string]any {
	return map[string]any{"policy": policy, "revision": revision}
}

// decodeOptionalJSON is decodeJSON with an empty body accepted: the reset
// endpoint's expected_revision may be omitted.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, into any) error {
	if err := httpx.DecodeJSON(w, r, into, maxJSONBody); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			return fmt.Errorf("%w: trailing content after JSON body", api.ErrInvalid)
		}
		return fmt.Errorf("%w: invalid JSON body", api.ErrInvalid)
	}
	return nil
}
