// Package http is the HTTP surface of capability/skills. It projects the user
// catalog/install/files/status/version-history/resolved routes and the admin
// catalog/files/curation/defaults routes onto JSON using foundation/httpx and
// fails closed on unauthenticated or non-admin requests.
package http

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
	"bashart/backend/foundation/identity"
)

const maxJSONBody = 4 << 20

// Deps is the HTTP surface's dependency statement.
type Deps struct {
	Catalog  api.SkillCatalog
	Admin    api.SkillAdmin
	Curation api.CurationService
	Defaults api.DefaultsService
	// User resolves the live authenticated principal; ok=false fails closed with 401.
	User func(*http.Request) (identity.Principal, bool)
	// AdminUser resolves a live administrator principal; any error fails closed.
	AdminUser func(*http.Request) (identity.Principal, error)
}

// Handler serves the user and admin skills routes.
type Handler struct {
	catalog   api.SkillCatalog
	admin     api.SkillAdmin
	curation  api.CurationService
	defaults  api.DefaultsService
	user      func(*http.Request) (identity.Principal, bool)
	adminUser func(*http.Request) (identity.Principal, error)
}

// New validates required ports and auth resolvers.
func New(deps Deps) (*Handler, error) {
	if deps.Catalog == nil || deps.Admin == nil || deps.Curation == nil || deps.Defaults == nil {
		return nil, errors.New("skills/http: Catalog, Admin, Curation and Defaults ports are required")
	}
	if deps.User == nil || deps.AdminUser == nil {
		return nil, errors.New("skills/http: User and AdminUser resolvers are required")
	}
	return &Handler{
		catalog:   deps.Catalog,
		admin:     deps.Admin,
		curation:  deps.Curation,
		defaults:  deps.Defaults,
		user:      deps.User,
		adminUser: deps.AdminUser,
	}, nil
}

// ServeHTTP dispatches all user and admin skills endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	// Admin routes
	case p == "/admin/skills":
		h.adminSkills(w, r)
	case strings.HasPrefix(p, "/admin/skills/"):
		h.adminSkillByID(w, r)
	case p == "/admin/skill-curation":
		h.adminCuration(w, r)
	case p == "/admin/agent/skill-defaults":
		h.adminDefaults(w, r)
	// User routes (static segments before /skills/{id})
	case p == "/skills":
		h.userSkills(w, r)
	case p == "/skills/curation":
		h.userCuration(w, r)
	case p == "/skills/categories":
		h.userCategories(w, r)
	case strings.HasPrefix(p, "/skills/categories/"):
		h.userCategoryByID(w, r)
	case p == "/skills/install":
		h.userInstall(w, r)
	case p == "/skills/install/zip":
		h.userInstallZip(w, r)
	case p == "/skills/install/zip/bundle/inspect":
		h.userInspectZipBundle(w, r)
	case p == "/skills/install/zip/bundle/install":
		h.userInstallZipBundle(w, r)
	case p == "/skills/resolved":
		h.userResolved(w, r)
	case strings.HasPrefix(p, "/skills/"):
		h.userSkillByID(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown skills route")
	}
}

// ---------------------------------------------------------------------------
// User routes
// ---------------------------------------------------------------------------

func (h *Handler) userSkills(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		query := api.ListSkillsQuery{
			Scope:      strings.TrimSpace(q.Get("scope")),
			Keyword:    strings.TrimSpace(q.Get("q")),
			CategoryID: strings.TrimSpace(q.Get("category_id")),
			Page:       parsePositiveInt(q.Get("page"), 1),
			PageSize:   parsePositiveInt(q.Get("page_size"), api.DefaultPageSize),
		}
		page, err := h.catalog.ListSkills(r.Context(), principal, query)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, page)
	case http.MethodPost:
		var body api.CreateSkillInput
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
			writeDecodeError(w, err)
			return
		}
		created, err := h.catalog.CreateSkill(r.Context(), principal, body)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, created)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) userCuration(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireUser(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	snap, err := h.curation.GetCuration(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, snap)
}

func (h *Handler) userCategories(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		cats, err := h.catalog.ListCategories(r.Context(), principal)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": cats})
	case http.MethodPost:
		var body api.CreateCategoryInput
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
			writeDecodeError(w, err)
			return
		}
		cat, err := h.catalog.CreateCategory(r.Context(), principal, body)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, cat)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) userCategoryByID(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/skills/categories/"), "/")
	if id == "" || strings.Contains(id, "/") {
		httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown skill category route")
		return
	}
	if r.Method != http.MethodDelete {
		methodNotAllowed(w, "DELETE")
		return
	}
	if err := h.catalog.DeleteCategory(r.Context(), principal, id); err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *Handler) userInstall(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body api.InstallSkillInput
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		writeDecodeError(w, err)
		return
	}
	detail, err := h.catalog.InstallSkill(r.Context(), principal, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, detail)
}

func (h *Handler) userInstallZip(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	archive, filename, ok := readZipUpload(w, r)
	defer cleanupMultipart(r)
	if !ok {
		return
	}
	collection := r.FormValue("collection")
	if len(r.Form["collection"]) > 1 || (collection != "" && collection != "true" && collection != "false") {
		httpx.WriteError(w, http.StatusBadRequest, "skills.invalid", "collection must be true or false")
		return
	}
	detail, err := h.catalog.InstallSkillZip(r.Context(), principal, api.InstallSkillZipInput{
		Collection: collection == "true",
		Archive:    archive,
		Filename:   filename,
		Name:       strings.TrimSpace(r.FormValue("name")),
		Summary:    strings.TrimSpace(r.FormValue("summary")),
		Slug:       strings.TrimSpace(r.FormValue("slug")),
		Path:       strings.TrimSpace(r.FormValue("path")),
		CategoryID: strings.TrimSpace(r.FormValue("category_id")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, detail)
}

// userInspectZipBundle previews the skill roots of one multipart ZIP upload.
func (h *Handler) userInspectZipBundle(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	archive, filename, ok := readZipUpload(w, r)
	defer cleanupMultipart(r)
	if !ok {
		return
	}
	preview, err := h.catalog.InspectSkillZipBundle(r.Context(), principal, api.InspectSkillZipBundleInput{
		Archive:  archive,
		Filename: filename,
		Path:     strings.TrimSpace(r.FormValue("path")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, preview)
}

// userInstallZipBundle installs the selected skill roots of one multipart ZIP
// upload. Repeated "paths" fields select roots from the bundle preview;
// repeated "tags" fields and category_id apply to every selected root.
func (h *Handler) userInstallZipBundle(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	archive, filename, ok := readZipUpload(w, r)
	defer cleanupMultipart(r)
	if !ok {
		return
	}
	result, err := h.catalog.InstallSkillZipBundle(r.Context(), principal, api.InstallSkillZipBundleInput{
		Archive:    archive,
		Filename:   filename,
		Path:       strings.TrimSpace(r.FormValue("path")),
		Paths:      multipartValues(r, "paths"),
		Tags:       multipartValues(r, "tags"),
		CategoryID: strings.TrimSpace(r.FormValue("category_id")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// readZipUpload parses the multipart envelope shared by the local ZIP upload
// routes and returns the bounded archive bytes plus the uploaded filename. The
// caller owns cleanup of r.MultipartForm after this returns.
func readZipUpload(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	// Bound total multipart envelope slightly above the archive limit to leave room for form metadata.
	r.Body = http.MaxBytesReader(w, r.Body, api.MaxUploadedZipBytes+(1<<20))
	if err := r.ParseMultipartForm(api.MaxUploadedZipBytes + (1 << 20)); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "skills.too_large", "zip upload exceeds maximum size")
			return nil, "", false
		}
		httpx.WriteError(w, http.StatusBadRequest, "skills.body", "invalid multipart zip upload")
		return nil, "", false
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "skills.invalid", "zip file field is required")
		return nil, "", false
	}
	defer file.Close()
	archive, err := io.ReadAll(io.LimitReader(file, api.MaxUploadedZipBytes+1))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "skills.body", "failed to read zip upload")
		return nil, "", false
	}
	if int64(len(archive)) > api.MaxUploadedZipBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "skills.too_large", "zip archive exceeds maximum size")
		return nil, "", false
	}
	filename := ""
	if header != nil {
		filename = header.Filename
	}
	return archive, filename, true
}

func cleanupMultipart(r *http.Request) {
	if r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

// multipartValues returns one repeated multipart form field in submit order.
func multipartValues(r *http.Request, key string) []string {
	if r.MultipartForm == nil {
		return nil
	}
	raw := r.MultipartForm.Value[key]
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, strings.TrimSpace(v))
	}
	return out
}

func (h *Handler) userResolved(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	snap, err := h.catalog.ResolveSkills(r.Context(), principal, scope)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, snap)
}

func (h *Handler) userSkillByID(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	parts := splitPath(strings.TrimPrefix(r.URL.Path, "/skills/"))
	if len(parts) == 0 || parts[0] == "" {
		httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown skills route")
		return
	}
	id := parts[0]
	if len(parts) == 1 {
		h.userSkillItem(w, r, principal, id)
		return
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "favorite":
			h.userFavorite(w, r, principal, id)
			return
		case "add":
			h.userAdd(w, r, principal, id)
			return
		case "library-category":
			h.userLibraryCategory(w, r, principal, id)
			return
		case "files":
			h.userSkillFiles(w, r, principal, id)
			return
		case "status":
			h.userSkillStatus(w, r, principal, id)
			return
		}
	}
	if len(parts) == 4 && parts[1] == "versions" && parts[2] != "" && parts[3] == "files" {
		h.userSkillVersionFiles(w, r, principal, id, parts[2])
		return
	}
	httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown skills route")
}

func (h *Handler) userSkillItem(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	switch r.Method {
	case http.MethodGet:
		detail, err := h.catalog.GetSkill(r.Context(), principal, id)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, detail)
	case http.MethodPut:
		in, ok := decodeUpdateSkill(w, r)
		if !ok {
			return
		}
		detail, err := h.catalog.UpdateSkill(r.Context(), principal, id, in)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, detail)
	case http.MethodDelete:
		if err := h.catalog.DeleteSkill(r.Context(), principal, id); err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		methodNotAllowed(w, "GET, PUT, DELETE")
	}
}

func (h *Handler) userFavorite(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	var fav bool
	switch r.Method {
	case http.MethodPost:
		fav = true
		var body struct {
			Favorite *bool `json:"favorite"`
		}
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil && !errors.Is(err, io.EOF) {
			writeDecodeError(w, err)
			return
		}
		if body.Favorite != nil {
			fav = *body.Favorite
		}
	case http.MethodDelete:
		fav = false
	default:
		methodNotAllowed(w, "POST, DELETE")
		return
	}
	state, err := h.catalog.MarkFavorite(r.Context(), principal, id, fav)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, state)
}

func (h *Handler) userAdd(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	var added bool
	switch r.Method {
	case http.MethodPost:
		added = true
		var body struct {
			Added *bool `json:"added"`
		}
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil && !errors.Is(err, io.EOF) {
			writeDecodeError(w, err)
			return
		}
		if body.Added != nil {
			added = *body.Added
		}
	case http.MethodDelete:
		added = false
	default:
		methodNotAllowed(w, "POST, DELETE")
		return
	}
	state, err := h.catalog.MarkAdded(r.Context(), principal, id, added)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, state)
}

// userLibraryCategory assigns the caller's personal library category for one
// visible skill. An empty library_category_id clears the assignment.
func (h *Handler) userLibraryCategory(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	if r.Method != http.MethodPut {
		methodNotAllowed(w, "PUT")
		return
	}
	var body struct {
		LibraryCategoryID string `json:"library_category_id"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		writeDecodeError(w, err)
		return
	}
	state, err := h.catalog.AssignLibraryCategory(r.Context(), principal, id, body.LibraryCategoryID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, state)
}

func (h *Handler) userSkillFiles(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	switch r.Method {
	case http.MethodGet:
		res, err := h.catalog.ReadSkillFiles(r.Context(), principal, id)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
	case http.MethodPut:
		in, ok := decodeSaveFiles(w, r)
		if !ok {
			return
		}
		res, err := h.catalog.SaveSkillFiles(r.Context(), principal, id, in)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// userSkillStatus lets an owner move their own user-scoped skill between draft
// and published. Disabled remains an administrator-only status.
func (h *Handler) userSkillStatus(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	if r.Method != http.MethodPut {
		methodNotAllowed(w, "PUT")
		return
	}
	in, ok := decodeStatusUpdate(w, r)
	if !ok {
		return
	}
	updated, err := h.catalog.UpdateMySkillStatus(r.Context(), principal, id, in)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

// userSkillVersionFiles returns one immutable historical version's files.
func (h *Handler) userSkillVersionFiles(w http.ResponseWriter, r *http.Request, principal identity.Principal, id, versionID string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	res, err := h.catalog.ReadSkillVersionFiles(r.Context(), principal, id, versionID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// ---------------------------------------------------------------------------
// Admin routes
// ---------------------------------------------------------------------------

func (h *Handler) adminSkills(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	q := r.URL.Query()
	query := api.AdminSkillQuery{
		Keyword:  strings.TrimSpace(q.Get("q")),
		Status:   strings.TrimSpace(q.Get("status")),
		Scope:    strings.TrimSpace(q.Get("scope")),
		Tag:      strings.TrimSpace(q.Get("tag")),
		Page:     parsePositiveInt(q.Get("page"), 1),
		PageSize: parsePositiveInt(q.Get("page_size"), api.DefaultPageSize),
	}
	page, err := h.admin.AdminListSkills(r.Context(), principal, query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) adminSkillByID(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	parts := splitPath(strings.TrimPrefix(r.URL.Path, "/admin/skills/"))
	if len(parts) == 0 {
		httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown admin skills route")
		return
	}
	id := parts[0]
	if len(parts) == 1 {
		h.adminSkillItem(w, r, principal, id)
		return
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "status":
			h.adminSkillStatus(w, r, principal, id)
			return
		case "files":
			h.adminSkillFiles(w, r, principal, id)
			return
		}
	}
	httpx.WriteError(w, http.StatusNotFound, "skills.route", "unknown admin skills route")
}

func (h *Handler) adminSkillItem(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	switch r.Method {
	case http.MethodGet:
		detail, err := h.admin.AdminGetSkill(r.Context(), principal, id)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, detail)
	case http.MethodPut:
		in, ok := decodeUpdateSkill(w, r)
		if !ok {
			return
		}
		detail, err := h.admin.AdminUpdateSkill(r.Context(), principal, id, in)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, detail)
	case http.MethodDelete:
		if err := h.admin.AdminDeleteSkill(r.Context(), principal, id); err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		methodNotAllowed(w, "GET, PUT, DELETE")
	}
}

func (h *Handler) adminSkillStatus(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	if r.Method != http.MethodPatch {
		methodNotAllowed(w, "PATCH")
		return
	}
	in, ok := decodeStatusUpdate(w, r)
	if !ok {
		return
	}
	updated, err := h.admin.AdminUpdateSkillStatus(r.Context(), principal, id, in)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

// decodeStatusUpdate validates the shared status update body for both the
// owner and admin status routes. An omitted expected_revision means "current
// revision"; an explicit value must be positive.
func decodeStatusUpdate(w http.ResponseWriter, r *http.Request) (api.UpdateSkillStatusInput, bool) {
	var body struct {
		Status           string `json:"status"`
		ExpectedRevision *int64 `json:"expected_revision"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		writeDecodeError(w, err)
		return api.UpdateSkillStatusInput{}, false
	}
	var expected int64
	if body.ExpectedRevision != nil {
		if *body.ExpectedRevision < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "skills.revision", "expected_revision must be a positive integer")
			return api.UpdateSkillStatusInput{}, false
		}
		expected = *body.ExpectedRevision
	}
	return api.UpdateSkillStatusInput{
		Status:           body.Status,
		ExpectedRevision: expected,
	}, true
}

func (h *Handler) adminSkillFiles(w http.ResponseWriter, r *http.Request, principal identity.Principal, id string) {
	switch r.Method {
	case http.MethodGet:
		res, err := h.admin.AdminReadSkillFiles(r.Context(), principal, id)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
	case http.MethodPut:
		in, ok := decodeSaveFiles(w, r)
		if !ok {
			return
		}
		res, err := h.admin.AdminSaveSkillFiles(r.Context(), principal, id, in)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func (h *Handler) adminCuration(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		snap, err := h.curation.GetAdminCuration(r.Context(), principal)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, snap)
	case http.MethodPut:
		var body struct {
			ExpectedRevision *int64                   `json:"expected_revision"`
			Roots            []api.CurationRoot       `json:"roots"`
			Categories       []api.CurationCategory   `json:"categories"`
			Assignments      []api.CurationAssignment `json:"assignments"`
		}
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
			writeDecodeError(w, err)
			return
		}
		if body.ExpectedRevision == nil || *body.ExpectedRevision < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "skills.revision", "expected_revision must be a non-negative integer")
			return
		}
		snap, err := h.curation.UpdateCuration(r.Context(), principal, api.UpdateCurationInput{
			ExpectedRevision: *body.ExpectedRevision,
			Roots:            body.Roots,
			Categories:       body.Categories,
			Assignments:      body.Assignments,
		})
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, snap)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func (h *Handler) adminDefaults(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		scope := strings.TrimSpace(r.URL.Query().Get("scope"))
		snap, err := h.defaults.GetAgentSkillDefaults(r.Context(), principal, scope)
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, snap)
	case http.MethodPut:
		var body struct {
			Scope            string                       `json:"scope"`
			ExpectedRevision *int64                       `json:"expected_revision"`
			Items            []api.AgentSkillDefaultInput `json:"items"`
		}
		if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
			writeDecodeError(w, err)
			return
		}
		if body.ExpectedRevision == nil || *body.ExpectedRevision < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "skills.revision", "expected_revision must be a non-negative integer")
			return
		}
		scope := strings.TrimSpace(body.Scope)
		if scope == "" {
			scope = strings.TrimSpace(r.URL.Query().Get("scope"))
		}
		snap, err := h.defaults.UpdateAgentSkillDefaults(r.Context(), principal, api.UpdateAgentSkillDefaultsInput{
			Scope:            scope,
			ExpectedRevision: *body.ExpectedRevision,
			Items:            body.Items,
		})
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, snap)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// ---------------------------------------------------------------------------
// Auth, decode and error helpers
// ---------------------------------------------------------------------------

func (h *Handler) requireUser(w http.ResponseWriter, r *http.Request) (identity.Principal, bool) {
	principal, ok := h.user(r)
	if !ok || strings.TrimSpace(principal.UserID) == "" {
		httpx.WriteError(w, http.StatusUnauthorized, "skills.unauthenticated", "authentication is required")
		return identity.Principal{}, false
	}
	return principal, true
}

func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (identity.Principal, bool) {
	principal, err := h.adminUser(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		if err != nil && errclass.ClassOf(err) == errclass.ClassUnauthenticated {
			httpx.WriteError(w, http.StatusUnauthorized, "skills.unauthenticated", "authentication is required")
			return identity.Principal{}, false
		}
		httpx.WriteError(w, http.StatusForbidden, "skills.forbidden", "administrator authorization is required")
		return identity.Principal{}, false
	}
	return principal, true
}

func decodeUpdateSkill(w http.ResponseWriter, r *http.Request) (api.UpdateSkillInput, bool) {
	var body struct {
		Name             *string   `json:"name"`
		Summary          *string   `json:"summary"`
		Tags             *[]string `json:"tags"`
		IconResourceID   *string   `json:"icon_resource_id"`
		CategoryID       *string   `json:"category_id"`
		ExpectedRevision *int64    `json:"expected_revision"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		writeDecodeError(w, err)
		return api.UpdateSkillInput{}, false
	}
	var expected int64
	if body.ExpectedRevision != nil {
		if *body.ExpectedRevision < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "skills.revision", "expected_revision must be a positive integer")
			return api.UpdateSkillInput{}, false
		}
		expected = *body.ExpectedRevision
	}
	return api.UpdateSkillInput{
		Name:             body.Name,
		Summary:          body.Summary,
		Tags:             body.Tags,
		IconResourceID:   body.IconResourceID,
		CategoryID:       body.CategoryID,
		ExpectedRevision: expected,
	}, true
}

func decodeSaveFiles(w http.ResponseWriter, r *http.Request) (api.SaveSkillFilesInput, bool) {
	var body api.SaveSkillFilesInput
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		writeDecodeError(w, err)
		return api.SaveSkillFilesInput{}, false
	}
	if strings.TrimSpace(body.BaseVersionID) == "" {
		httpx.WriteError(w, http.StatusBadRequest, "skills.invalid", "base_version_id is required")
		return api.SaveSkillFilesInput{}, false
	}
	return body, true
}

func parsePositiveInt(raw string, fallback int) int {
	v := httpx.ParseIntDefault(raw, fallback)
	if v < 1 {
		return fallback
	}
	return v
}

func splitPath(rest string) []string {
	trimmed := strings.Trim(rest, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func writeDecodeError(w http.ResponseWriter, err error) {
	if httpx.IsTooLarge(err) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "skills.too_large", "request body exceeds maximum size")
		return
	}
	httpx.WriteError(w, http.StatusBadRequest, "skills.body", "invalid JSON request body")
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "skills.method", "method not allowed")
}

func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrUnsupported):
		httpx.WriteError(w, http.StatusNotImplemented, "skills.unsupported", err.Error())
	case errors.Is(err, api.ErrUnauthenticated):
		httpx.WriteError(w, http.StatusUnauthorized, "skills.unauthenticated", "authentication is required")
	case errors.Is(err, api.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "skills.forbidden", "permission denied")
	case errors.Is(err, api.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "skills.not_found", "skill does not exist")
	case errors.Is(err, api.ErrRevisionConflict):
		httpx.WriteError(w, http.StatusConflict, "skills.revision_conflict", "skill revision or base_version_id is stale")
	case errors.Is(err, api.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "skills.conflict", err.Error())
	case errors.Is(err, api.ErrInvalidRequest):
		httpx.WriteError(w, http.StatusBadRequest, "skills.invalid", err.Error())
	case errors.Is(err, api.ErrStoreUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, "skills.unavailable", "skills store unavailable")
	default:
		code := errclass.Code(err)
		if code == "" {
			code = "skills.internal"
		}
		httpx.WriteError(w, errclass.ClassOf(err).HTTPStatus(), code, "skills request failed")
	}
}
