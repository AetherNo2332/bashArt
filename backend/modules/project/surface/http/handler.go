// Package http projects the project service onto the project REST surface. It
// carries no business rule: principal resolution, ownership, archive checks,
// write gate, reference ledger calls and residency decisions all stay in the
// module and capability layers.
package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
	"bashart/backend/modules/project/api"
)

const maxBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Service   api.Service
	Principal func(r *http.Request) (api.Principal, error)
}

// Handler serves /api/projects and /api/admin/projects routes.
type Handler struct {
	service   api.Service
	principal func(r *http.Request) (api.Principal, error)
}

// New validates the surface dependencies.
func New(deps Deps) (*Handler, error) {
	if deps.Service == nil || deps.Principal == nil {
		return nil, errors.New("project/http: Service and Principal are required")
	}
	return &Handler{service: deps.Service, principal: deps.Principal}, nil
}

// ServeHTTP routes one project REST request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path == "/api/admin/projects/summary" {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusNotFound, "project.route", "not found")
			return
		}
		h.adminSummary(w, r)
		return
	}
	if !strings.HasPrefix(path, "/api/projects") {
		writeError(w, http.StatusNotFound, "project.route", "not found")
		return
	}
	rest := strings.TrimPrefix(path, "/api/projects")
	rest = strings.TrimPrefix(rest, "/")
	parts := []string{}
	if rest != "" {
		parts = strings.Split(rest, "/")
	}
	switch len(parts) {
	case 0:
		switch r.Method {
		case http.MethodGet:
			h.listProjects(w, r)
		case http.MethodPost:
			h.createProject(w, r)
		default:
			writeError(w, http.StatusNotFound, "project.route", "not found")
		}
	case 1:
		id := parts[0]
		switch r.Method {
		case http.MethodGet:
			h.getProject(w, r, id)
		case http.MethodPatch:
			h.renameProject(w, r, id)
		case http.MethodDelete:
			h.deleteProject(w, r, id)
		default:
			writeError(w, http.StatusNotFound, "project.route", "not found")
		}
	case 2:
		id, sub := parts[0], parts[1]
		switch {
		case sub == "archive" && r.Method == http.MethodPost:
			h.archiveProject(w, r, id)
		case sub == "folders" && r.Method == http.MethodGet:
			h.listFolders(w, r, id)
		case sub == "folders" && r.Method == http.MethodPost:
			h.createFolder(w, r, id)
		case sub == "assets" && r.Method == http.MethodGet:
			h.listAssetLinks(w, r, id)
		case sub == "assets" && r.Method == http.MethodPost:
			h.linkAsset(w, r, id)
		case sub == "canvases" && r.Method == http.MethodGet:
			h.listCanvases(w, r, id)
		case sub == "canvases" && r.Method == http.MethodPost:
			h.linkCanvas(w, r, id)
		case sub == "history" && r.Method == http.MethodGet:
			h.history(w, r, id)
		default:
			writeError(w, http.StatusNotFound, "project.route", "not found")
		}
	case 3:
		id, sub, item := parts[0], parts[1], parts[2]
		switch sub {
		case "folders":
			h.folderItem(w, r, id, item)
		case "assets":
			h.assetItem(w, r, id, item)
		case "canvases":
			h.canvasItem(w, r, id, item)
		default:
			writeError(w, http.StatusNotFound, "project.route", "not found")
		}
	case 4:
		id, sub, item, action := parts[0], parts[1], parts[2], parts[3]
		switch {
		case sub == "folders" && action == "move" && r.Method == http.MethodPost:
			h.moveFolder(w, r, id, item)
		case sub == "assets" && action == "move" && r.Method == http.MethodPost:
			h.moveAssetLink(w, r, id, item)
		default:
			writeError(w, http.StatusNotFound, "project.route", "not found")
		}
	default:
		writeError(w, http.StatusNotFound, "project.route", "not found")
	}
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (api.Principal, bool) {
	principal, err := h.principal(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "project.unauthenticated", "authentication is required")
		return api.Principal{}, false
	}
	return principal, true
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	query := api.ListQuery{Cursor: r.URL.Query().Get("cursor")}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "project.invalid", "invalid limit")
			return
		}
		query.Limit = parsed
	}
	page, err := h.service.ListProjects(r.Context(), p, query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request api.CreateProjectRequest
	if !decode(w, r, &request, false) {
		return
	}
	result, err := h.service.CreateProject(r.Context(), p, request)
	if err != nil {
		writeClassified(w, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (h *Handler) getProject(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	detail, err := h.service.GetProject(r.Context(), p, id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

type renameRequest struct {
	Name             string `json:"name"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
}

func (h *Handler) renameProject(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request renameRequest
	if !decode(w, r, &request, false) {
		return
	}
	project, err := h.service.RenameProject(r.Context(), p, id, request.Name, request.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
}

type archiveRequest struct {
	ExpectedRevision int64 `json:"expected_revision,omitempty"`
}

func (h *Handler) archiveProject(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request archiveRequest
	if !decode(w, r, &request, true) {
		return
	}
	project, err := h.service.ArchiveProject(r.Context(), p, id, request.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
}

func (h *Handler) deleteProject(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteProject(r.Context(), p, id); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (h *Handler) listFolders(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	folders, err := h.service.ListFolders(r.Context(), p, id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (h *Handler) createFolder(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request api.CreateFolderRequest
	if !decode(w, r, &request, false) {
		return
	}
	folder, err := h.service.CreateFolder(r.Context(), p, id, request)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"folder": folder})
}

type moveRequest struct {
	ParentID string `json:"parent_id,omitempty"`
}

func (h *Handler) folderItem(w http.ResponseWriter, r *http.Request, id, folderID string) {
	switch r.Method {
	case http.MethodPatch:
		p, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		var request renameRequest
		if !decode(w, r, &request, false) {
			return
		}
		folder, err := h.service.RenameFolder(r.Context(), p, id, folderID, request.Name)
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"folder": folder})
	case http.MethodDelete:
		p, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		if err := h.service.DeleteFolder(r.Context(), p, id, folderID); err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	default:
		writeError(w, http.StatusNotFound, "project.route", "not found")
	}
}

func (h *Handler) moveFolder(w http.ResponseWriter, r *http.Request, id, folderID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request moveRequest
	if !decode(w, r, &request, true) {
		return
	}
	folder, err := h.service.MoveFolder(r.Context(), p, id, folderID, request.ParentID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folder": folder})
}

func (h *Handler) listAssetLinks(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	links, err := h.service.ListAssetLinks(r.Context(), p, id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_links": links})
}

func (h *Handler) linkAsset(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request api.LinkAssetRequest
	if !decode(w, r, &request, false) {
		return
	}
	link, err := h.service.LinkAsset(r.Context(), p, id, request)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"asset_link": link})
}

func (h *Handler) assetItem(w http.ResponseWriter, r *http.Request, id, linkID string) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusNotFound, "project.route", "not found")
		return
	}
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	link, err := h.service.UnlinkAsset(r.Context(), p, id, linkID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_link": link, "unlinked": true})
}

func (h *Handler) listCanvases(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	canvases, err := h.service.ListCanvasLinks(r.Context(), p, id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canvases": canvases})
}

func (h *Handler) linkCanvas(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request api.LinkCanvasRequest
	if !decode(w, r, &request, false) {
		return
	}
	link, err := h.service.LinkCanvas(r.Context(), p, id, request)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"canvas_link": link})
}

func (h *Handler) canvasItem(w http.ResponseWriter, r *http.Request, id, canvasID string) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusNotFound, "project.route", "not found")
		return
	}
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	link, err := h.service.UnlinkCanvas(r.Context(), p, id, canvasID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canvas_link": link, "unlinked": true})
}

type moveAssetRequest struct {
	FolderID string `json:"folder_id,omitempty"`
}

func (h *Handler) moveAssetLink(w http.ResponseWriter, r *http.Request, id, linkID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request moveAssetRequest
	if !decode(w, r, &request, true) {
		return
	}
	link, err := h.service.MoveAssetLink(r.Context(), p, id, linkID, request.FolderID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset_link": link})
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request, id string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "project.invalid", "invalid limit")
			return
		}
		limit = parsed
	}
	entries, err := h.service.History(r.Context(), p, id, limit)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) adminSummary(w http.ResponseWriter, r *http.Request) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	summary, err := h.service.AdminSummary(r.Context(), p)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary})
}

// decode reads one JSON body. optional allows an empty body (zero value).
func decode(w http.ResponseWriter, r *http.Request, target any, optional bool) bool {
	if err := httpx.DecodeJSON(w, r, target, maxBody); err != nil {
		if optional && errors.Is(err, io.EOF) {
			return true
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "project.json", "trailing content after JSON body")
		} else {
			writeError(w, http.StatusBadRequest, "project.json", "invalid JSON body")
		}
		return false
	}
	return true
}

func writeClassified(w http.ResponseWriter, err error) {
	code := errclass.Code(err)
	if code == "" {
		code = "project.error"
	}
	status := errclass.ClassOf(err).HTTPStatus()
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = "project request failed"
	}
	writeError(w, status, code, message)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
