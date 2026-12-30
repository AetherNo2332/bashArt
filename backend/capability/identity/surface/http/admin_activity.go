package http

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/identity/api"
)

// adminActivityPrefix is the path root of the administrator login-activity
// metrics surface. Like the policy surface it lives under /identity/ rather
// than /admin/users/ (that prefix treats a single segment as an account id).
const adminActivityPrefix = "/identity/admin/activity"

// adminActivityRoutes dispatches GET /identity/admin/activity. The injected
// admin gate resolves the session and role behind the 401/403 split, then the
// actor id comes from the gate, never from a request field or query parameter.
func (h *Handler) adminActivityRoutes(w http.ResponseWriter, r *http.Request) {
	actorID, err := h.authorize(r.Context(), r)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if strings.TrimSpace(actorID) == "" {
		writeClassified(w, fmt.Errorf("%w: administrator authorization is required", api.ErrDenied))
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	h.serve(w, r, http.MethodGet, h.getActivity)
}

// getActivity serves the DAU/WAU/MAU snapshot and daily trend. The optional
// `days` query parameter bounds the trend window (1..90, default 30); a
// non-integer or out-of-range value is a 400.
func (h *Handler) getActivity(w http.ResponseWriter, r *http.Request) error {
	if h.activity == nil {
		return fmt.Errorf("%w: activity reader not wired", api.ErrUnavailable)
	}
	days := 0
	if raw := r.URL.Query().Get("days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("%w: days must be an integer", api.ErrInvalid)
		}
		if parsed != 0 && (parsed < api.ActivityTrendDaysMin || parsed > api.ActivityTrendDaysMax) {
			return fmt.Errorf("%w: days must be between %d and %d",
				api.ErrInvalid, api.ActivityTrendDaysMin, api.ActivityTrendDaysMax)
		}
		days = parsed
	}
	result, err := h.activity.UserActivityMetrics(r.Context(), api.UserActivityQuery{TrendDays: days})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
