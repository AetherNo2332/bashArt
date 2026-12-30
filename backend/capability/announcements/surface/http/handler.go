// Package http is the HTTP surface of capability/announcements. It projects the
// announcement feed / read-mark axis and the banner active axis onto wire JSON
// and maps classified errors to statuses. It holds no announcement rule: the
// caller is always the resolved session, never a request field.
package http

import (
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const maxJSONBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Announcements      api.AnnouncementAdmin
	AnnouncementReader api.AnnouncementReader
	Banners            api.BannerAdmin
	BannerReader       api.BannerReader
	// UserID resolves the live session caller; ok=false fails closed with 401.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator actor; any error fails closed.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the announcements and banner routes.
type Handler struct {
	announcements    api.AnnouncementAdmin
	announcementRead api.AnnouncementReader
	banners          api.BannerAdmin
	bannerReader     api.BannerReader
	userID           func(*http.Request) (string, bool)
	adminActor       func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Announcements == nil || deps.AnnouncementReader == nil || deps.Banners == nil || deps.BannerReader == nil {
		return nil, errors.New("announcements/http: all four capability ports are required")
	}
	if deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("announcements/http: Deps.UserID and Deps.AdminActor are required")
	}
	return &Handler{
		announcements: deps.Announcements, announcementRead: deps.AnnouncementReader,
		banners: deps.Banners, bannerReader: deps.BannerReader,
		userID: deps.UserID, adminActor: deps.AdminActor,
	}, nil
}

// ServeHTTP routes the announcements and banner endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/announcements":
		h.userFeed(w, r)
	case r.URL.Path == "/announcements/read":
		h.userMarkRead(w, r)
	case r.URL.Path == "/admin/announcements":
		h.adminAnnouncements(w, r)
	case strings.HasPrefix(r.URL.Path, "/admin/announcements/"):
		h.adminAnnouncementByID(w, r)
	case r.URL.Path == "/banner-announcements":
		h.publicBanners(w, r)
	case r.URL.Path == "/admin/banner-announcements":
		h.adminBanners(w, r)
	case strings.HasPrefix(r.URL.Path, "/admin/banner-announcements/"):
		h.adminBannerByID(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "announcements.route", "unknown announcements route")
	}
}

// ---------------------------------------------------------------------------
// User announcement axis
// ---------------------------------------------------------------------------

func (h *Handler) userFeed(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "announcements.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	feed, err := h.announcementRead.Feed(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, feed)
}

func (h *Handler) userMarkRead(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "announcements.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body api.MarkReadInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON object with announcement_ids")
		return
	}
	if err := h.announcementRead.MarkRead(r.Context(), caller, body.AnnouncementIDs); err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, api.MarkReadResult{MarkedRead: true})
}

// ---------------------------------------------------------------------------
// Admin announcement axis
// ---------------------------------------------------------------------------

func (h *Handler) adminAnnouncements(w http.ResponseWriter, r *http.Request) {
	if _, err := h.adminActor(r); err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.adminAnnouncementPage(w, r)
	case http.MethodPost:
		h.adminAnnouncementCreate(w, r)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) adminAnnouncementPage(w http.ResponseWriter, r *http.Request) {
	query := parseAdminAnnouncementQuery(r)
	page, err := h.announcements.PageAnnouncements(r.Context(), query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) adminAnnouncementCreate(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	var body api.CreateAnnouncementInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON announcement object")
		return
	}
	created, err := h.announcements.CreateAnnouncement(r.Context(), actor, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) adminAnnouncementByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/admin/announcements/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 1 && parts[0] != "" {
		h.adminAnnouncementUpdate(w, r, parts[0])
		return
	}
	if len(parts) == 2 && parts[1] == "close" && parts[0] != "" {
		h.adminAnnouncementClose(w, r, parts[0])
		return
	}
	httpx.WriteError(w, http.StatusNotFound, "announcements.route", "unknown announcement route")
}

func (h *Handler) adminAnnouncementUpdate(w http.ResponseWriter, r *http.Request, id string) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodPatch {
		methodNotAllowed(w, "PATCH")
		return
	}
	var body api.UpdateAnnouncementInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON announcement patch")
		return
	}
	if !validateExpectedRevision(w, body.ExpectedRevision) {
		return
	}
	updated, err := h.announcements.UpdateAnnouncement(r.Context(), actor, id, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) adminAnnouncementClose(w http.ResponseWriter, r *http.Request, id string) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body api.CloseAnnouncementInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON announcement close request")
		return
	}
	if !validateExpectedRevision(w, body.ExpectedRevision) {
		return
	}
	closed, err := h.announcements.CloseAnnouncement(r.Context(), actor, id, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, closed)
}

// ---------------------------------------------------------------------------
// Banner axis
// ---------------------------------------------------------------------------

func (h *Handler) publicBanners(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	banners, err := h.bannerReader.ActiveBanners(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, api.ActiveBannerList{Items: banners})
}

func (h *Handler) adminBanners(w http.ResponseWriter, r *http.Request) {
	if _, err := h.adminActor(r); err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.adminBannerPage(w, r)
	case http.MethodPost:
		h.adminBannerCreate(w, r)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) adminBannerPage(w http.ResponseWriter, r *http.Request) {
	query := parseAdminBannerQuery(r)
	page, err := h.banners.PageBanners(r.Context(), query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) adminBannerCreate(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	var body api.CreateBannerInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON banner object")
		return
	}
	created, err := h.banners.CreateBanner(r.Context(), actor, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) adminBannerByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/admin/banner-announcements/")
	id := strings.Trim(rest, "/")
	if id == "" || strings.Contains(id, "/") {
		httpx.WriteError(w, http.StatusNotFound, "announcements.route", "unknown banner route")
		return
	}
	switch r.Method {
	case http.MethodPut:
		h.adminBannerUpdate(w, r, id)
	case http.MethodDelete:
		h.adminBannerDelete(w, r, id)
	default:
		methodNotAllowed(w, "PUT, DELETE")
	}
}

func (h *Handler) adminBannerUpdate(w http.ResponseWriter, r *http.Request, id string) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	var body api.UpdateBannerInput
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.body", "request body must be a JSON banner patch")
		return
	}
	if !validateExpectedRevision(w, body.ExpectedRevision) {
		return
	}
	updated, err := h.banners.UpdateBanner(r.Context(), actor, id, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) adminBannerDelete(w http.ResponseWriter, r *http.Request, id string) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "announcements.forbidden", "administrator authorization is required")
		return
	}
	if err := h.banners.DeleteBanner(r.Context(), actor, id); err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, api.DeleteBannerResult{Deleted: true})
}

// ---------------------------------------------------------------------------
// Query and decode helpers
// ---------------------------------------------------------------------------

func parseAdminAnnouncementQuery(r *http.Request) api.AdminAnnouncementQuery {
	params := r.URL.Query()
	query := api.AdminAnnouncementQuery{Page: 1, PageSize: api.DefaultPageSize}
	if raw := strings.TrimSpace(params.Get("page")); raw != "" {
		if page := httpx.ParseIntDefault(raw, 1); page > 0 {
			query.Page = page
		}
	}
	if raw := strings.TrimSpace(params.Get("page_size")); raw != "" {
		if pageSize := httpx.ParseIntDefault(raw, api.DefaultPageSize); pageSize > 0 {
			query.PageSize = pageSize
		}
	}
	query.Keyword = strings.TrimSpace(params.Get("keyword"))
	query.Status = strings.TrimSpace(params.Get("status"))
	return query
}

func parseAdminBannerQuery(r *http.Request) api.AdminBannerQuery {
	params := r.URL.Query()
	query := api.AdminBannerQuery{Page: 1, PageSize: api.DefaultPageSize}
	if raw := strings.TrimSpace(params.Get("page")); raw != "" {
		if page := httpx.ParseIntDefault(raw, 1); page > 0 {
			query.Page = page
		}
	}
	if raw := strings.TrimSpace(params.Get("page_size")); raw != "" {
		if pageSize := httpx.ParseIntDefault(raw, api.DefaultPageSize); pageSize > 0 {
			query.PageSize = pageSize
		}
	}
	query.Keyword = strings.TrimSpace(params.Get("keyword"))
	query.Status = strings.TrimSpace(params.Get("status"))
	return query
}

// validateExpectedRevision requires every compare-and-swap write to carry the
// positive revision the administrator read. A missing or non-positive value
// never reaches the capability and is rejected as a 400.
func validateExpectedRevision(w http.ResponseWriter, raw int64) bool {
	if raw == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.revision", "expected_revision is required")
		return false
	}
	if raw < 1 {
		httpx.WriteError(w, http.StatusBadRequest, "announcements.revision", "expected_revision must be a positive integer")
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return httpx.DecodeJSON(w, r, dst, maxJSONBody)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "announcements.method", "method not allowed")
}

func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	httpx.WriteError(w, class.HTTPStatus(), code, message)
}

func classify(err error) (errclass.Class, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest):
		return errclass.ClassInvalid, "announcements.invalid", err.Error()
	case errors.Is(err, api.ErrNotFound):
		return errclass.ClassNotFound, "announcements.not_found", "announcement does not exist"
	case errors.Is(err, api.ErrRevisionConflict):
		return errclass.ClassConflict, "announcements.conflict", "announcement revision is stale"
	case errors.Is(err, api.ErrStoreUnavailable):
		return errclass.ClassUnavailable, "announcements.unavailable", "announcements store unavailable"
	}
	if code := errclass.Code(err); code != "" {
		return errclass.ClassOf(err), code, "announcements request failed"
	}
	return errclass.ClassOf(err), "announcements.internal", "announcements request failed"
}
