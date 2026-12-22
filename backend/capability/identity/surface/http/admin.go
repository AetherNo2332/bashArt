package http

import (
	"fmt"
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
	if strings.TrimSpace(actorID) == "" {
		writeClassified(w, fmt.Errorf("%w: administrator authorization is required", api.ErrDenied))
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
	case r.URL.Path == adminUsersPrefix+"/bulk-disable":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		h.post(w, r, h.adminBulkDisable(actorID))
	case strings.HasPrefix(r.URL.Path, adminUsersPrefix+"/"):
		id, action, ok := splitAdminUserPath(strings.TrimPrefix(r.URL.Path, adminUsersPrefix+"/"))
		if !ok {
			writeError(w, http.StatusNotFound, "identity.route", "unknown admin route")
			return
		}
		if action == "disable" {
			if r.Method != http.MethodPost {
				methodNotAllowed(w, "POST")
				return
			}
			h.post(w, r, h.adminDisable(actorID, id))
			return
		}
		switch r.Method {
		case http.MethodGet:
			h.serve(w, r, http.MethodGet, h.adminDetail(actorID, id))
		case http.MethodPatch:
			h.serve(w, r, http.MethodPatch, h.adminUpdate(actorID, id))
		default:
			methodNotAllowed(w, "GET, PATCH")
		}
	default:
		writeError(w, http.StatusNotFound, "identity.route", "unknown admin route")
	}
}

// splitAdminUserPath splits a tail of "<id>" or "<id>/disable" into the user id
// and the optional action. Any other shape is refused so an extra path segment
// cannot silently address an existing account.
func splitAdminUserPath(tail string) (id, action string, ok bool) {
	trimmed := strings.Trim(tail, "/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && parts[0] != "" {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[1] == "disable" {
		if parts[0] == "" {
			return "", "", false
		}
		return parts[0], parts[1], true
	}
	return "", "", false
}

// The capability DTOs are transport-neutral. These unexported wire projections
// pin the snake_case JSON field names the administrator web adapter consumes
// (items/total/page/page_size, phone/identities, disabled/skipped) and keep
// every list an array rather than null.
type adminUserPageWire struct {
	Items    []api.AdminUserSummary `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
}

type adminUserDetailWire struct {
	api.AdminUserSummary
	Phone      string         `json:"phone"`
	Identities []api.Identity `json:"identities"`
}

type bulkDisableResultWire struct {
	Disabled []string `json:"disabled"`
	Skipped  []string `json:"skipped"`
}

func adminUserPageToWire(page api.AdminUserPage) adminUserPageWire {
	items := page.Items
	if items == nil {
		items = []api.AdminUserSummary{}
	}
	return adminUserPageWire{Items: items, Total: page.Total, Page: page.Page, PageSize: page.PageSize}
}

func adminUserDetailToWire(detail api.AdminUserDetail) adminUserDetailWire {
	identities := detail.Identities
	if identities == nil {
		identities = []api.Identity{}
	}
	return adminUserDetailWire{AdminUserSummary: detail.AdminUserSummary, Phone: detail.Phone, Identities: identities}
}

func bulkDisableResultToWire(result api.BulkDisableResult) bulkDisableResultWire {
	disabled, skipped := result.Disabled, result.Skipped
	if disabled == nil {
		disabled = []string{}
	}
	if skipped == nil {
		skipped = []string{}
	}
	return bulkDisableResultWire{Disabled: disabled, Skipped: skipped}
}

func (h *Handler) adminList(actorID string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		query := api.AdminUserQuery{
			Search:   r.URL.Query().Get("search"),
			Role:     r.URL.Query().Get("role"),
			Status:   r.URL.Query().Get("status"),
			Group:    r.URL.Query().Get("group"),
			Promoter: queryPromoter(r),
			Page:     queryInt(r, "page", 1),
			PageSize: queryInt(r, "page_size", 20),
		}
		page, err := h.admin.List(r.Context(), query)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, adminUserPageToWire(page))
		return nil
	}
}

func (h *Handler) adminDetail(actorID, id string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		detail, err := h.admin.Detail(r.Context(), id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, adminUserDetailToWire(detail))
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
		writeJSON(w, http.StatusCreated, adminUserDetailToWire(detail))
		return nil
	}
}

func (h *Handler) adminUpdate(actorID, id string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			DisplayName *string `json:"display_name"`
			Role        *string `json:"role"`
			Status      *string `json:"status"`
			UserGroup   *string `json:"user_group"`
			IsPromoter  *bool   `json:"is_promoter"`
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
		writeJSON(w, http.StatusOK, bulkDisableResultToWire(result))
		return nil
	}
}

// queryPromoter reads the optional promoter filter. Only the literal "true" and
// "false" select a filter; a missing or unrecognised value returns nil so an
// unknown query value cannot silently change the existing list behaviour.
func queryPromoter(r *http.Request) *bool {
	switch strings.TrimSpace(r.URL.Query().Get("promoter")) {
	case "true":
		value := true
		return &value
	case "false":
		value := false
		return &value
	default:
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
