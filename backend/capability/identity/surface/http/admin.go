package http

import (
	"net/http"
	"strings"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/httpx"
)

// adminUsersPrefix is the path root of the administrator directory surface.
const adminUsersPrefix = "/admin/users"

// adminRoutes dispatches one /admin/users request after the admin gate has
// resolved the acting account id. The actor id comes from the gate, never a
// request field or body.
func (h *Handler) adminRoutes(w http.ResponseWriter, r *http.Request) {
	actorID, err := h.authorize(r.Context(), r)
	if err != nil {
		writeClassified(w, err)
		return
	}

	switch {
	case r.URL.Path == adminUsersPrefix:
		switch r.Method {
		case http.MethodGet:
			h.serve(w, r, http.MethodGet, h.adminList(actorID))
		case http.MethodPost:
			h.serve(w, r, http.MethodPost, h.adminCreate(actorID))
		default:
			methodNotAllowed(w, "GET, POST")
		}
	case r.URL.Path == adminUsersPrefix+"/bulk-disable" && r.Method == http.MethodPost:
		h.post(w, r, h.adminBulkDisable(actorID))
	case strings.HasPrefix(r.URL.Path, adminUsersPrefix+"/"):
		id, action := splitAdminUserPath(strings.TrimPrefix(r.URL.Path, adminUsersPrefix+"/"))
		switch r.Method {
		case http.MethodGet:
			h.serve(w, r, http.MethodGet, h.adminDetail(actorID, id))
		case http.MethodPatch, http.MethodPut:
			h.serve(w, r, http.MethodPatch, h.adminUpdate(actorID, id))
		case http.MethodPost:
			if action == "disable" {
				h.post(w, r, h.adminDisable(actorID, id))
				return
			}
			methodNotAllowed(w, "GET, PATCH, POST")
		default:
			methodNotAllowed(w, "GET, PATCH, POST")
		}
	default:
		writeError(w, http.StatusNotFound, "identity.route", "unknown admin route")
	}
}

// splitAdminUserPath splits a tail of "<id>" or "<id>/disable" into the user id
// and the optional action.
func splitAdminUserPath(tail string) (id, action string) {
	trimmed := strings.Trim(tail, "/")
	if trimmed == "" {
		return "", ""
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 2 && parts[1] == "disable" {
		return parts[0], parts[1]
	}
	return parts[0], ""
}

func (h *Handler) adminList(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		query := api.AdminUserQuery{
			Search:   r.URL.Query().Get("search"),
			Role:     r.URL.Query().Get("role"),
			Status:   r.URL.Query().Get("status"),
			Group:    r.URL.Query().Get("group"),
			Page:     queryInt(r, "page", 1),
			PageSize: queryInt(r, "page_size", 20),
		}
		page, err := h.admin.List(r.Context(), query)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	}
}

func (h *Handler) adminDetail(actorID, id string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		detail, err := h.admin.Detail(r.Context(), id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, detail)
		return nil
	}
}

func (h *Handler) adminCreate(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Username    string `json:"username"`
			Email       string `json:"email"`
			Phone       string `json:"phone"`
			Password    string `json:"password"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
			UserGroup   string `json:"user_group"`
			IsPromoter  bool   `json:"is_promoter"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return err
		}
		detail, err := h.admin.Create(r.Context(), actorID, api.AdminUserCreateRequest{
			Username:    body.Username,
			Email:       body.Email,
			Phone:       body.Phone,
			Password:    body.Password,
			DisplayName: body.DisplayName,
			Role:        body.Role,
			UserGroup:   body.UserGroup,
			IsPromoter:  body.IsPromoter,
		})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusCreated, detail)
		return nil
	}
}

func (h *Handler) adminUpdate(actorID, id string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
			Status      string `json:"status"`
			UserGroup   string `json:"user_group"`
			IsPromoter  bool   `json:"is_promoter"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return err
		}
		if err := h.admin.Update(r.Context(), actorID, id, api.AdminUserUpdateRequest{
			DisplayName: body.DisplayName,
			Role:        body.Role,
			Status:      body.Status,
			UserGroup:   body.UserGroup,
			IsPromoter:  body.IsPromoter,
		}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (h *Handler) adminDisable(actorID, id string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := h.admin.Disable(r.Context(), actorID, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (h *Handler) adminBulkDisable(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			UserIDs []string `json:"user_ids"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return err
		}
		result, err := h.admin.BulkDisable(r.Context(), actorID, body.UserIDs)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, result)
		return nil
	}
}

// queryInt reads a bounded positive integer query parameter, falling back to
// def when the parameter is absent or malformed.
func queryInt(r *http.Request, name string, def int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def
	}
	value := httpx.ParseIntDefault(raw, def)
	if value < 1 {
		return def
	}
	return value
}
