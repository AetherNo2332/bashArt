// Package http is the HTTP surface of capability/assets. It projects the asset
// contract (ingest, quota, signed resolve, deletion and catalog) onto wire JSON
// and maps classified capability errors onto statuses; it owns no business rule
// of its own.
//
// Every route is auth-first: the caller is always the live session resolved by
// the injected UserID port (401 when absent), never a body or query field.
// Ownership is enforced by the capability (a foreign asset or resource is
// reported as not found); the surface only forwards the resolved caller as the
// owner. Administrative routes resolve the caller first and then require a live
// administrator through AdminActor (403 when the caller is not one).
//
// Byte-adding writes are wrapped by Guard before reaching this handler. Reads
// and DELETE are exempt there, so an account over its storage grant can still
// read its quota, resolve its own URLs and delete resources.
package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/assets"
	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
	"bashart/backend/foundation/httpx"
)

const (
	// maxJSONBody is the request cap of JSON endpoints (same 1 MiB wire bound the
	// other HTTP surfaces use).
	maxJSONBody = 1 << 20
	// maxUploadKeyLength bounds a client-chosen upload identity. The key becomes
	// part of the derived object key, so the HTTP boundary accepts only a safe
	// path segment.
	maxUploadKeyLength = 128
)

// Maintenance is the admin-triggered sweep port (satisfied by assets.Module).
// Each method is one existing outbox/backfill rule; the surface only exposes
// the trigger and never re-implements the sweep.
type Maintenance interface {
	RetryDeletions(ctx context.Context, owner string, limit int) (int, error)
	DrainOffloads(ctx context.Context, owner string, limit int) (int, error)
	BackfillProbe(ctx context.Context, owner string) (int, error)
}

// ReadTokens authenticates a sealed read descriptor and returns it only to the
// user it was issued for (satisfied by assets.Module).
type ReadTokens interface {
	DecodeReadToken(ctx context.Context, userID, token string) (access.Descriptor, error)
}

// AdminResources is the admin storage-management port (satisfied by assets.Module).
// The surface only exposes the listing, statistics and administrator delete;
// reference arbitration and the deletion rules stay in the capability.
type AdminResources interface {
	ListResources(ctx context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error)
	StorageStats(ctx context.Context) (api.AdminStorageStats, error)
	DeleteResourcesAsAdmin(ctx context.Context, resourceIDs []string) (api.DeleteResult, error)
	TestPlatformStorage(ctx context.Context) (api.StorageProbeResult, error)
	ReadResourceAsAdmin(ctx context.Context, resourceID string) (api.Resource, []byte, error)
	ReadResourceStreamAsAdmin(ctx context.Context, resourceID, mode string, start, length int64) (api.Resource, io.ReadCloser, int64, error)
	ListOffloadJobs(ctx context.Context, filter api.JobFilter) (api.OffloadJobPage, error)
	ListDeletionJobs(ctx context.Context, filter api.JobFilter) (api.DeletionJobPage, error)
	AdminSalvage(ctx context.Context, actor string, req api.SalvageRequest) (api.SalvageResult, error)
}

// UserOSS is the caller-owned OSS settings port (satisfied by assets.Module).
// The surface only forwards the resolved caller; revision history, credential
// sealing and the write routing decision stay in the capability.
type UserOSS interface {
	CurrentUserOSS(ctx context.Context, userID string) (api.UserOSSSettingsView, error)
	SaveUserOSS(ctx context.Context, userID string, req api.SaveUserOSSRequest) (api.UserOSSConfig, error)
	TestUserOSS(ctx context.Context, userID string) (api.UserOSSTestResult, error)
}

// MigrationAdmin is the storage-migration operational port (satisfied by
// assets.Module). The surface only exposes the list, backfill and retry
// triggers; the copy, verify and binding-switch rules stay in the capability.
type MigrationAdmin interface {
	ListMigrationJobs(ctx context.Context, filter api.MigrationFilter) (api.MigrationPage, error)
	BackfillMigration(ctx context.Context, targetLocationID string, limit int) (int, int, error)
	RetryMigration(ctx context.Context, jobID string) error
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Resources   api.ResourceManager
	Catalog     api.AssetCatalog
	Media       api.MediaProber
	Maintenance Maintenance
	ReadTokens  ReadTokens
	Admin       AdminResources
	Migration   MigrationAdmin
	UserOSS     UserOSS
	// Policy is the assets runtime policy read/write port (satisfied by
	// assets.Module). A nil port fails closed on the policy routes instead of
	// serving a fabricated document.
	Policy api.AssetsPolicyAdmin
	// UserID resolves the authenticated caller from the request (session cookie
	// or bearer token). It is required: a nil port fails closed in New.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator session and returns its account
	// id. It is required for the /assets/admin/ routes; a nil port fails closed.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the assets routes.
type Handler struct {
	resources   api.ResourceManager
	catalog     api.AssetCatalog
	media       api.MediaProber
	maintenance Maintenance
	readTokens  ReadTokens
	admin       AdminResources
	migration   MigrationAdmin
	userOSS     UserOSS
	policy      api.AssetsPolicyAdmin
	userID      func(*http.Request) (string, bool)
	adminActor  func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Resources == nil || deps.Catalog == nil || deps.Media == nil {
		return nil, errors.New("assets/http: Deps.Resources, Deps.Catalog and Deps.Media are required")
	}
	if deps.Maintenance == nil || deps.ReadTokens == nil || deps.Admin == nil {
		return nil, errors.New("assets/http: Deps.Maintenance, Deps.ReadTokens and Deps.Admin are required")
	}
	// UserOSS is wired by the assembly batch (B8c). Until then the OSS settings
	// routes fail closed instead of returning a fabricated config.
	if deps.UserID == nil {
		return nil, errors.New("assets/http: Deps.UserID is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("assets/http: Deps.AdminActor is required")
	}
	return &Handler{
		resources:   deps.Resources,
		catalog:     deps.Catalog,
		media:       deps.Media,
		maintenance: deps.Maintenance,
		readTokens:  deps.ReadTokens,
		admin:       deps.Admin,
		migration:   deps.Migration,
		userOSS:     deps.UserOSS,
		policy:      deps.Policy,
		userID:      deps.UserID,
		adminActor:  deps.AdminActor,
	}, nil
}

// ServeHTTP routes the caller-facing assets endpoints. The guard wraps this
// handler for byte-adding writes; reads and DELETE reach it and authenticate
// here.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == "/assets/resolve":
		h.serveCaller(w, r, http.MethodGet, h.resolve)
	case path == "/assets/uploads/reserve":
		h.serveCaller(w, r, http.MethodPost, h.reserveUpload)
	case path == "/assets/uploads/chunk":
		h.serveCaller(w, r, http.MethodPost, h.uploadChunk)
	case path == "/assets/uploads/complete":
		h.serveCaller(w, r, http.MethodPost, h.completeUpload)
	case path == "/assets/register":
		h.serveCaller(w, r, http.MethodPost, h.registerResource)
	case path == "/assets/probe":
		h.serveCaller(w, r, http.MethodPost, h.probeMedia)
	case path == "/assets/settings/oss":
		h.serveUserOSSSettings(w, r)
	case path == "/assets/settings/oss/test":
		h.serveCaller(w, r, http.MethodPost, h.testUserOSS)
	case path == "/assets/catalog/folders":
		h.serveCatalogFolders(w, r)
	case path == "/assets/catalog/assets":
		h.serveCaller(w, r, http.MethodPost, h.createAsset)
	case strings.HasPrefix(path, "/assets/catalog/assets/"):
		h.serveCatalogAsset(w, r)
	case strings.HasPrefix(path, "/assets/catalog/versions/"):
		h.serveCatalogVersion(w, r)
	case strings.HasPrefix(path, "/assets/uploads/"):
		uploadKey := strings.TrimPrefix(path, "/assets/uploads/")
		if uploadKey == "" || strings.Contains(uploadKey, "/") {
			h.routeNotFound(w)
			return
		}
		h.serveCaller(w, r, http.MethodDelete, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.releaseUpload(w, r, caller, uploadKey)
		})
	case path == "/assets/resources":
		h.serveCaller(w, r, http.MethodGet, h.listResources)
	case path == "/assets/trash":
		h.serveCaller(w, r, http.MethodGet, h.listTrash)
	case path == "/assets/resources/trash":
		h.serveCaller(w, r, http.MethodPost, h.trashResources)
	case path == "/assets/resources/restore":
		h.serveCaller(w, r, http.MethodPost, h.restoreResources)
	case path == "/assets/resources/purge":
		// DELETE is the quota guard's explicit exemption: an account whose
		// grace window expired must still be able to purge and reclaim storage.
		// POST is accepted for symmetry with the other batch lifecycle actions.
		h.serveResourceBatch(w, r, []string{http.MethodPost, http.MethodDelete}, h.purgeResources)
	case strings.HasPrefix(path, "/assets/resources/"):
		h.serveResourcePath(w, r)
	default:
		h.routeNotFound(w)
	}
}

// serveCatalogFolders routes GET (owner-scoped paginated folder listing) and
// POST (create folder) on the one catalog folder collection path.
func (h *Handler) serveCatalogFolders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.serveCaller(w, r, http.MethodGet, h.listFolders)
	case http.MethodPost:
		h.serveCaller(w, r, http.MethodPost, h.createFolder)
	default:
		if _, ok := h.caller(r); !ok {
			writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
			return
		}
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "assets.method", "method not allowed")
	}
}

// serveResourcePath routes /assets/resources/{id} (DELETE hard delete) and
// /assets/resources/{id}/scopes (POST bind, DELETE unbind).
func (h *Handler) serveResourcePath(w http.ResponseWriter, r *http.Request) {
	remainder := strings.TrimPrefix(r.URL.Path, "/assets/resources/")
	switch {
	case strings.HasSuffix(remainder, "/scopes"):
		resourceID := strings.TrimSuffix(remainder, "/scopes")
		if resourceID == "" || strings.Contains(resourceID, "/") {
			h.routeNotFound(w)
			return
		}
		h.serveResourceScopes(w, r, resourceID)
	case remainder != "" && !strings.Contains(remainder, "/"):
		h.serveCaller(w, r, http.MethodDelete, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.deleteResource(w, r, caller, remainder)
		})
	default:
		h.routeNotFound(w)
	}
}

// serveResourceScopes dispatches the scope binding methods of one resource.
func (h *Handler) serveResourceScopes(w http.ResponseWriter, r *http.Request, resourceID string) {
	switch r.Method {
	case http.MethodPost:
		h.serveCaller(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.bindResourceScope(w, r, caller, resourceID)
		})
	case http.MethodDelete:
		h.serveCaller(w, r, http.MethodDelete, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.unbindResourceScope(w, r, caller, resourceID)
		})
	default:
		if _, ok := h.caller(r); !ok {
			writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
			return
		}
		w.Header().Set("Allow", "POST, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "assets.method", "method not allowed")
	}
}

// serveResourceBatch authenticates first, then accepts any of the listed
// methods (the purge route accepts POST and the guard-exempt DELETE).
func (h *Handler) serveResourceBatch(w http.ResponseWriter, r *http.Request, methods []string, handle func(http.ResponseWriter, *http.Request, string)) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
		return
	}
	for _, method := range methods {
		if r.Method == method {
			handle(w, r, caller)
			return
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeError(w, http.StatusMethodNotAllowed, "assets.method", "method not allowed")
}

// ServeAdminHTTP routes the administrator-only assets endpoints. It is mounted
// without the quota guard so an administrator can still read a quota and raise
// a grant while the account being managed is over its limit.
func (h *Handler) ServeAdminHTTP(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.caller(r); !ok {
		writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
		return
	}
	actor, err := h.adminActor(r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "assets.forbidden", "administrator authorization is required")
		return
	}
	switch path := r.URL.Path; {
	case path == "/assets/admin/deletions/retry":
		h.serveAdmin(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			h.adminSweep(w, r, actor, "deletions", h.maintenance.RetryDeletions)
		})
	case path == "/assets/admin/offload/drain":
		h.serveAdmin(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			h.adminSweep(w, r, actor, "offload", h.maintenance.DrainOffloads)
		})
	case path == "/assets/admin/probe/backfill":
		h.serveAdmin(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			processed, err := h.maintenance.BackfillProbe(r.Context(), actor)
			if err != nil {
				WriteClassified(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"processed": processed})
		})
	case path == "/assets/admin/resources":
		h.serveAdmin(w, r, http.MethodGet, h.adminListResources)
	case path == "/assets/admin/resources/stats":
		h.serveAdmin(w, r, http.MethodGet, h.adminStorageStats)
	case path == "/assets/admin/resources/delete":
		h.serveAdmin(w, r, http.MethodPost, h.adminDeleteResources)
	case path == "/assets/admin/salvage":
		h.serveAdmin(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			h.adminSalvage(w, r, actor)
		})
	case path == "/assets/admin/storage/test":
		h.serveAdmin(w, r, http.MethodPost, h.adminStorageProbe)
	case path == "/assets/admin/offload-jobs":
		h.serveAdmin(w, r, http.MethodGet, h.adminListOffloadJobs)
	case path == "/assets/admin/deletion-jobs":
		h.serveAdmin(w, r, http.MethodGet, h.adminListDeletionJobs)
	case path == "/assets/admin/migrations":
		h.serveAdmin(w, r, http.MethodGet, h.adminListMigrations)
	case path == "/assets/admin/migrations/backfill":
		h.serveAdmin(w, r, http.MethodPost, h.adminBackfillMigrations)
	case path == "/assets/admin/policy":
		h.serveAdminPolicy(w, r, actor)
	case path == "/assets/admin/policy/reset":
		h.serveAdmin(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			h.resetAdminPolicy(w, r, actor)
		})
	case strings.HasPrefix(path, "/assets/admin/migrations/"):
		h.serveAdminMigrationRetry(w, r)
	case strings.HasPrefix(path, "/assets/admin/resources/"):
		h.serveAdminResourceFile(w, r)
	default:
		h.routeNotFound(w)
	}
}

// serveAdminPolicy dispatches GET (read the normalized policy document) and PUT
// (CAS save) on /assets/admin/policy. The caller is already authenticated and
// authorized as an administrator by ServeAdminHTTP.
func (h *Handler) serveAdminPolicy(w http.ResponseWriter, r *http.Request, actor string) {
	switch r.Method {
	case http.MethodGet:
		h.getAdminPolicy(w, r)
	case http.MethodPut:
		h.putAdminPolicy(w, r, actor)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// getAdminPolicy returns the normalized policy document plus its revision. A
// missing row is the built-in default at revision 0, never a 404.
func (h *Handler) getAdminPolicy(w http.ResponseWriter, r *http.Request) {
	if !h.policyReady(w) {
		return
	}
	doc, revision, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": doc, "revision": revision})
}

// putAdminPolicy saves one policy document under CAS as the live
// administrator. Validation failures are 400 and a stale expected_revision is
// 409; the response projects the stored document with the new revision.
func (h *Handler) putAdminPolicy(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.policyReady(w) {
		return
	}
	var body struct {
		Policy           api.AssetsPolicy `json:"policy"`
		ExpectedRevision int64            `json:"expected_revision"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	revision, err := h.policy.SavePolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	doc, _, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": doc, "revision": revision})
}

// resetAdminPolicy restores the built-in default policy under CAS as the live
// administrator. The body is optional; an absent expected_revision is 0.
func (h *Handler) resetAdminPolicy(w http.ResponseWriter, r *http.Request, actor string) {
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
		WriteClassified(w, err)
		return
	}
	doc, _, err := h.policy.GetPolicy(r.Context())
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": doc, "revision": revision})
}

// policyReady reports whether the policy port is wired. A missing port fails
// closed as unavailable rather than serving a fabricated policy.
func (h *Handler) policyReady(w http.ResponseWriter) bool {
	if h.policy == nil {
		WriteClassified(w, api.ErrStoreUnavailable)
		return false
	}
	return true
}

// serveCaller authenticates first, then checks the method, then runs the route.
func (h *Handler) serveCaller(w http.ResponseWriter, r *http.Request, method string, handle func(http.ResponseWriter, *http.Request, string)) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
		return
	}
	if r.Method != method {
		methodNotAllowed(w, method)
		return
	}
	handle(w, r, caller)
}

// serveAdmin checks the method of an already authenticated, already authorized
// administrator request.
func (h *Handler) serveAdmin(w http.ResponseWriter, r *http.Request, method string, handle http.HandlerFunc) {
	if r.Method != method {
		methodNotAllowed(w, method)
		return
	}
	handle(w, r)
}

func (h *Handler) caller(r *http.Request) (string, bool) {
	if h.userID == nil {
		return "", false
	}
	userID, ok := h.userID(r)
	userID = strings.TrimSpace(userID)
	if !ok || userID == "" {
		return "", false
	}
	return userID, true
}

func (h *Handler) routeNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "assets.route", "unknown assets route")
}

// resolve serves both forms of the resolve endpoint:
//
//   - ?resource_id=<id>&mode=file|playback signs one stable read URL (the URL
//     carries the sealed descriptor in its ?d= parameter);
//   - ?d=<token> authenticates that descriptor and returns it to its owner, so
//     a client can verify which resource and mode a signed URL addresses.
func (h *Handler) resolve(w http.ResponseWriter, r *http.Request, caller string) {
	query := r.URL.Query()
	token := strings.TrimSpace(query.Get("d"))
	resourceID := strings.TrimSpace(query.Get("resource_id"))
	mode := strings.TrimSpace(query.Get("mode"))
	switch {
	case token != "":
		if resourceID != "" || mode != "" {
			writeError(w, http.StatusBadRequest, "assets.invalid_input", "d cannot be combined with resource_id or mode")
			return
		}
		descriptor, err := h.readTokens.DecodeReadToken(r.Context(), caller, token)
		if err != nil {
			WriteClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"descriptor": descriptor})
	case resourceID != "":
		resolved, err := h.resources.ResolveURL(r.Context(), caller, resourceID, mode)
		if err != nil {
			WriteClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, resolved)
	default:
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "either d or resource_id is required")
	}
}

type uploadReserveRequest struct {
	UploadKey string `json:"upload_key"`
	TotalSize int64  `json:"total_size"`
}

// reserveUpload records the upload reservation before any byte moves. Quota and
// idempotency are the capability's; the surface only supplies the resolved
// caller and the wire fields.
func (h *Handler) reserveUpload(w http.ResponseWriter, r *http.Request, caller string) {
	var body uploadReserveRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if !validUploadKey(body.UploadKey) {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "upload_key must be 1-128 characters of [A-Za-z0-9._-] without '..'")
		return
	}
	reservation, err := h.resources.ReserveUpload(r.Context(), api.UploadRequest{
		UserID:    caller,
		UploadKey: body.UploadKey,
		TotalSize: body.TotalSize,
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"reservation": reservation})
}

// uploadChunk receives one raw chunk. Geometry, session reuse, the per-user
// session cap and expiry all live in ingest; the transport only bounds the read
// at the same chunk ceiling the capability enforces (8 MiB + 64 KiB).
func (h *Handler) uploadChunk(w http.ResponseWriter, r *http.Request, caller string) {
	query := r.URL.Query()
	uploadKey := query.Get("upload_key")
	if !validUploadKey(uploadKey) {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "upload_key must be 1-128 characters of [A-Za-z0-9._-] without '..'")
		return
	}
	index, err := strconv.ParseInt(strings.TrimSpace(query.Get("index")), 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "index must be a non-negative integer")
		return
	}
	totalSize, err := strconv.ParseInt(strings.TrimSpace(query.Get("total_size")), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "total_size must be an integer")
		return
	}
	data, tooLarge, readErr := readRawBody(r, assets.ChunkSize+assets.ChunkSizeTolerance)
	if readErr != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "chunk body could not be read")
		return
	}
	if tooLarge {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "chunk is larger than the chunk size limit")
		return
	}
	state, err := h.resources.UploadChunk(r.Context(), api.ChunkRequest{
		UserID:    caller,
		UploadKey: uploadKey,
		Index:     int32(index),
		TotalSize: totalSize,
		Data:      data,
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"session": state})
}

type uploadCompleteRequest struct {
	UploadKey string `json:"upload_key"`
	TotalSize int64  `json:"total_size"`
	Kind      string `json:"kind"`
	MimeType  string `json:"mime_type"`
}

// completeUpload joins the chunks, registers the resource and closes the
// session through CompleteChunk. A retry of an already registered upload
// returns the same resource.
func (h *Handler) completeUpload(w http.ResponseWriter, r *http.Request, caller string) {
	var body uploadCompleteRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if !validUploadKey(body.UploadKey) {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "upload_key must be 1-128 characters of [A-Za-z0-9._-] without '..'")
		return
	}
	resource, err := h.resources.CompleteChunk(r.Context(), api.UploadRequest{
		UserID:    caller,
		UploadKey: body.UploadKey,
		TotalSize: body.TotalSize,
		Kind:      body.Kind,
		MimeType:  body.MimeType,
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"resource": resource})
}

type registerRequest struct {
	UploadKey string `json:"upload_key"`
	TotalSize int64  `json:"total_size"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
	MimeType  string `json:"mime_type"`
}

// registerResource records a direct (client-side) or store (server-side)
// resource. The object key is always derived from the resolved caller and the
// upload key by the capability; the surface never accepts a client-named object
// key.
func (h *Handler) registerResource(w http.ResponseWriter, r *http.Request, caller string) {
	var body registerRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if !validUploadKey(body.UploadKey) {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "upload_key must be 1-128 characters of [A-Za-z0-9._-] without '..'")
		return
	}
	req := api.UploadRequest{
		UserID:    caller,
		UploadKey: body.UploadKey,
		TotalSize: body.TotalSize,
		Kind:      body.Kind,
		MimeType:  body.MimeType,
	}
	var (
		resource api.Resource
		err      error
	)
	switch strings.TrimSpace(body.Mode) {
	case "", assets.IngestDirect:
		resource, err = h.resources.RegisterDirect(r.Context(), req)
	case assets.IngestStore:
		resource, err = h.resources.RegisterStore(r.Context(), req)
	default:
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "mode must be direct or store")
		return
	}
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"resource": resource})
}

// probeMedia runs the pure-Go media parser over the request body. The body is
// bounded at the capability's local-video read ceiling; the parser rules
// (container, codecs, dimensions, transcode verdict) stay in probe.
func (h *Handler) probeMedia(w http.ResponseWriter, r *http.Request, _ string) {
	data, tooLarge, readErr := readRawBody(r, assets.MaxVideoReadBytes)
	if readErr != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "probe body could not be read")
		return
	}
	if tooLarge {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "media is larger than the probe read limit")
		return
	}
	info, err := h.media.Probe(data)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"probe": info})
}

// deleteResource deletes one resource owned by the caller. Deletion arbitrates
// references and physically deletes before the row; the status distinguishes a
// reference hold (409), a failed physical delete queued for retry (503) and a
// resource that is missing or not the caller's (404).
func (h *Handler) deleteResource(w http.ResponseWriter, r *http.Request, caller, resourceID string) {
	result, err := h.resources.DeleteResources(r.Context(), caller, []string{resourceID})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	switch {
	case len(result.Referenced) > 0:
		writeError(w, http.StatusConflict, "assets.referenced", "resource is still referenced")
	case len(result.Failed) > 0:
		writeError(w, http.StatusServiceUnavailable, "assets.unavailable", "resource deletion failed and is queued for retry")
	case len(result.Deleted) == 0:
		writeError(w, http.StatusNotFound, "assets.not_found", "resource not found")
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
	}
}

// releaseUpload cancels an upload: it releases the reservation of (caller,
// uploadKey). Releasing an absent reservation is a no-op, so the route always
// answers 204 for a well-formed key.
func (h *Handler) releaseUpload(w http.ResponseWriter, r *http.Request, caller, uploadKey string) {
	if !validUploadKey(uploadKey) {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "upload_key must be 1-128 characters of [A-Za-z0-9._-] without '..'")
		return
	}
	if err := h.resources.ReleaseUpload(r.Context(), caller, uploadKey); err != nil {
		WriteClassified(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// serveCatalogAsset routes /assets/catalog/assets/{id} and its versions.
func (h *Handler) serveCatalogAsset(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/assets/catalog/assets/"), "/")
	switch {
	case len(parts) == 1 && parts[0] != "":
		assetID := parts[0]
		h.serveCaller(w, r, http.MethodGet, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.getAsset(w, r, caller, assetID)
		})
	case len(parts) == 2 && parts[0] != "" && parts[1] == "versions":
		assetID := parts[0]
		h.serveCaller(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.addVersion(w, r, caller, assetID)
		})
	case len(parts) == 3 && parts[0] != "" && parts[1] == "versions" && parts[2] != "":
		assetID, rawVersion := parts[0], parts[2]
		h.serveCaller(w, r, http.MethodGet, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.pinVersion(w, r, caller, assetID, rawVersion)
		})
	default:
		h.routeNotFound(w)
	}
}

// serveCatalogVersion routes /assets/catalog/versions/{id}/representations.
func (h *Handler) serveCatalogVersion(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/assets/catalog/versions/"), "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] == "representations" {
		versionID := parts[0]
		h.serveCaller(w, r, http.MethodPost, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.addRepresentation(w, r, caller, versionID)
		})
		return
	}
	h.routeNotFound(w)
}

type folderCreateRequest struct {
	ParentID string `json:"parent_id"`
	Name     string `json:"name"`
}

func (h *Handler) createFolder(w http.ResponseWriter, r *http.Request, caller string) {
	var body folderCreateRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	folder, err := h.catalog.CreateFolder(r.Context(), caller, body.ParentID, body.Name)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"folder": folder})
}

type assetCreateRequest struct {
	FolderID string `json:"folder_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

func (h *Handler) createAsset(w http.ResponseWriter, r *http.Request, caller string) {
	var body assetCreateRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	asset, err := h.catalog.Create(r.Context(), caller, body.FolderID, body.Name, body.Kind)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"asset": asset})
}

func (h *Handler) getAsset(w http.ResponseWriter, r *http.Request, caller, assetID string) {
	asset, err := h.catalog.Get(r.Context(), caller, assetID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"asset": asset})
}

type versionCreateRequest struct {
	ResourceID string `json:"resource_id"`
}

func (h *Handler) addVersion(w http.ResponseWriter, r *http.Request, caller, assetID string) {
	var body versionCreateRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	version, err := h.catalog.AddVersion(r.Context(), caller, assetID, body.ResourceID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"version": version})
}

type representationCreateRequest struct {
	Kind       string `json:"kind"`
	ResourceID string `json:"resource_id"`
}

func (h *Handler) addRepresentation(w http.ResponseWriter, r *http.Request, caller, versionID string) {
	var body representationCreateRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	representation, err := h.catalog.AddRepresentation(r.Context(), caller, versionID, body.Kind, body.ResourceID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"representation": representation})
}

// pinVersion is the reference-side check exposed as a read: Pin verifies the
// version exists, carries a resource and belongs to the caller's asset, and
// returns the pinned version with its representations.
func (h *Handler) pinVersion(w http.ResponseWriter, r *http.Request, caller, assetID, rawVersion string) {
	version, err := strconv.ParseInt(strings.TrimSpace(rawVersion), 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "version must be a positive integer")
		return
	}
	pinned, err := h.catalog.Pin(r.Context(), caller, assetID, int32(version))
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"version": pinned})
}

// serveUserOSSSettings dispatches GET (read the masked current config plus
// revision history) and PUT (append one revision) on the caller's OSS settings.
func (h *Handler) serveUserOSSSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.serveCaller(w, r, http.MethodGet, h.getCurrentUserOSS)
	case http.MethodPut:
		h.serveCaller(w, r, http.MethodPut, h.saveUserOSS)
	default:
		if _, ok := h.caller(r); !ok {
			writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required")
			return
		}
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, http.StatusMethodNotAllowed, "assets.method", "method not allowed")
	}
}

// getCurrentUserOSS returns the masked active config and non-secret history.
func (h *Handler) getCurrentUserOSS(w http.ResponseWriter, r *http.Request, caller string) {
	if !h.userOSSReady(w) {
		return
	}
	view, err := h.userOSS.CurrentUserOSS(r.Context(), caller)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"settings": view})
}

// saveUserOSS appends one OSS revision. A blank credential pair preserves the
// previous sealed credential; the secret is never echoed back.
func (h *Handler) saveUserOSS(w http.ResponseWriter, r *http.Request, caller string) {
	if !h.userOSSReady(w) {
		return
	}
	var req api.SaveUserOSSRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	config, err := h.userOSS.SaveUserOSS(r.Context(), caller, req)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"settings": config})
}

// testUserOSS runs the saved-config connectivity self-check.
func (h *Handler) testUserOSS(w http.ResponseWriter, r *http.Request, caller string) {
	if !h.userOSSReady(w) {
		return
	}
	result, err := h.userOSS.TestUserOSS(r.Context(), caller)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"probe": result})
}

// userOSSReady reports whether the OSS settings port is wired. A missing port
// fails closed as unavailable rather than serving a fabricated config.
func (h *Handler) userOSSReady(w http.ResponseWriter) bool {
	if h.userOSS == nil {
		WriteClassified(w, api.ErrStorageConnectionFailed)
		return false
	}
	return true
}

type adminLimitRequest struct {
	Limit int `json:"limit"`
}

// parseResourceFilter parses the shared resource listing query. Caller routes
// always bind UserID to the resolved caller and refuse an explicit foreign
// user_id; the admin route may omit user_id to span owners. defaultState
// applies when neither state nor trashed is supplied; forceState overrides
// both (the /assets/trash listing always lists trashed rows).
func (h *Handler) parseResourceFilter(w http.ResponseWriter, r *http.Request, caller string, admin bool, defaultState, forceState string) (api.AdminResourceFilter, bool) {
	query := r.URL.Query()
	page, pageSize, ok := parseAdminPagination(query.Get("page"), query.Get("page_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "page and page_size must be integers")
		return api.AdminResourceFilter{}, false
	}
	filter := api.AdminResourceFilter{
		Keyword:  strings.TrimSpace(query.Get("keyword")),
		Kind:     strings.TrimSpace(query.Get("kind")),
		Location: strings.TrimSpace(query.Get("location")),
		Provider: strings.TrimSpace(query.Get("provider")),
		Bucket:   strings.TrimSpace(query.Get("bucket")),
		Status:   strings.TrimSpace(query.Get("status")),
		Sort:     strings.TrimSpace(query.Get("sort")),
		Page:     page,
		PageSize: pageSize,
	}
	requestedUser := strings.TrimSpace(query.Get("user_id"))
	if admin {
		filter.UserID = requestedUser
	} else {
		if requestedUser != "" && requestedUser != caller {
			writeError(w, http.StatusForbidden, "assets.forbidden", "a caller may only list its own resources")
			return api.AdminResourceFilter{}, false
		}
		filter.UserID = caller
	}
	state := strings.TrimSpace(query.Get("state"))
	switch trashed := strings.TrimSpace(query.Get("trashed")); trashed {
	case "":
	case "true", "1":
		if state != "" && state != api.ResourceStateTrashed && state != "all" {
			writeError(w, http.StatusBadRequest, "assets.invalid_input", "trashed conflicts with state")
			return api.AdminResourceFilter{}, false
		}
		state = api.ResourceStateTrashed
	case "false", "0":
		if state != "" && state != api.ResourceStateActive && state != "all" {
			writeError(w, http.StatusBadRequest, "assets.invalid_input", "trashed conflicts with state")
			return api.AdminResourceFilter{}, false
		}
		state = api.ResourceStateActive
	default:
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "trashed must be true or false")
		return api.AdminResourceFilter{}, false
	}
	switch state {
	case "":
		state = defaultState
	case "all":
		state = ""
	case api.ResourceStateActive, api.ResourceStateTrashed:
	default:
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "state must be active, trashed or all")
		return api.AdminResourceFilter{}, false
	}
	if forceState != "" {
		state = forceState
	}
	filter.State = state

	var scopes []api.ResourceScope
	if v := strings.TrimSpace(query.Get("project_id")); v != "" {
		scopes = append(scopes, api.ResourceScope{Type: "project", ID: v})
	}
	if v := strings.TrimSpace(query.Get("canvas_id")); v != "" {
		scopes = append(scopes, api.ResourceScope{Type: "canvas", ID: v})
	}
	scopeType, scopeID := strings.TrimSpace(query.Get("scope_type")), strings.TrimSpace(query.Get("scope_id"))
	if (scopeType == "") != (scopeID == "") {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "scope_type and scope_id must be supplied together")
		return api.AdminResourceFilter{}, false
	}
	if scopeType != "" {
		scopes = append(scopes, api.ResourceScope{Type: scopeType, ID: scopeID})
	}
	filter.Scopes = scopes
	return filter, true
}

// listResources returns one page of the caller's active resources. The caller
// identity is always the owner; state/project/canvas filters only narrow that
// owner's rows.
func (h *Handler) listResources(w http.ResponseWriter, r *http.Request, caller string) {
	filter, ok := h.parseResourceFilter(w, r, caller, false, api.ResourceStateActive, "")
	if !ok {
		return
	}
	h.writeResourcePage(w, r, filter)
}

// listTrash returns one page of the caller's recycle bin: resources carrying
// the trash seal, including rows whose hard-delete retry failed (their
// DeletionPending/DeletionError fields explain the failure).
func (h *Handler) listTrash(w http.ResponseWriter, r *http.Request, caller string) {
	filter, ok := h.parseResourceFilter(w, r, caller, false, api.ResourceStateTrashed, api.ResourceStateTrashed)
	if !ok {
		return
	}
	h.writeResourcePage(w, r, filter)
}

// adminListResources returns one page of resources across users, filtered by
// the same query contract as the caller listing (user_id may be omitted to
// span owners; state defaults to all). page defaults to 1 and page_size to 20
// (clamped 1..100); a non-integer value is a 400 invalid input.
func (h *Handler) adminListResources(w http.ResponseWriter, r *http.Request) {
	filter, ok := h.parseResourceFilter(w, r, "", true, "", "")
	if !ok {
		return
	}
	pageResult, err := h.admin.ListResources(r.Context(), filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":     pageResult.Items,
		"total":     pageResult.Total,
		"page":      pageResult.Page,
		"page_size": pageResult.PageSize,
	})
}

// writeResourcePage forwards one resource listing call and projects its page.
func (h *Handler) writeResourcePage(w http.ResponseWriter, r *http.Request, filter api.AdminResourceFilter) {
	pageResult, err := h.resources.ListResources(r.Context(), filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":     pageResult.Items,
		"total":     pageResult.Total,
		"page":      pageResult.Page,
		"page_size": pageResult.PageSize,
	})
}

type resourceIDsRequest struct {
	ResourceIDs []string `json:"resource_ids"`
}

// decodeResourceIDs decodes a batch lifecycle body and refuses an empty list
// before the capability is called.
func decodeResourceIDs(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var body resourceIDsRequest
	if !decodeJSON(w, r, &body) {
		return nil, false
	}
	if len(body.ResourceIDs) == 0 {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "resource_ids must not be empty")
		return nil, false
	}
	return body.ResourceIDs, true
}

// trashResources moves owned, unreferenced resources into the recycle bin. The
// classified result reports moved (Trashed), failed, referenced and missing
// targets; a referenced resource is never sealed.
func (h *Handler) trashResources(w http.ResponseWriter, r *http.Request, caller string) {
	ids, ok := decodeResourceIDs(w, r)
	if !ok {
		return
	}
	result, err := h.resources.TrashResources(r.Context(), caller, ids)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
}

// restoreResources restores owned trashed resources. A row owned by a failed
// hard-delete retry stays Failed with reason deletion_pending.
func (h *Handler) restoreResources(w http.ResponseWriter, r *http.Request, caller string) {
	ids, ok := decodeResourceIDs(w, r)
	if !ok {
		return
	}
	result, err := h.resources.RestoreResources(r.Context(), caller, ids)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
}

// purgeResources permanently deletes owned resources (object first, then row)
// through the existing deletion arbitration. It answers both POST (batch
// symmetry) and DELETE (exempt from the quota write guard, so an over-limit
// account can still reclaim storage). The classified result reports Deleted,
// Failed, Referenced and NotFound with reasons; usage is reclaimed only for
// rows that were actually deleted.
func (h *Handler) purgeResources(w http.ResponseWriter, r *http.Request, caller string) {
	ids, ok := decodeResourceIDs(w, r)
	if !ok {
		return
	}
	result, err := h.resources.DeleteResources(r.Context(), caller, ids)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
}

type resourceScopeRequest struct {
	ScopeType string `json:"scope_type"`
	ScopeID   string `json:"scope_id"`
}

// bindResourceScope records one opaque ownership scope on an owned resource.
func (h *Handler) bindResourceScope(w http.ResponseWriter, r *http.Request, caller, resourceID string) {
	var body resourceScopeRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	scope := api.ResourceScope{Type: body.ScopeType, ID: body.ScopeID}
	if err := h.resources.BindResourceScope(r.Context(), caller, resourceID, scope); err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"scope": api.ResourceScope{
		Type: strings.TrimSpace(body.ScopeType), ID: strings.TrimSpace(body.ScopeID),
	}})
}

// unbindResourceScope removes one ownership scope binding of an owned resource.
func (h *Handler) unbindResourceScope(w http.ResponseWriter, r *http.Request, caller, resourceID string) {
	query := r.URL.Query()
	scope := api.ResourceScope{Type: strings.TrimSpace(query.Get("scope_type")), ID: strings.TrimSpace(query.Get("scope_id"))}
	if err := h.resources.UnbindResourceScope(r.Context(), caller, resourceID, scope); err != nil {
		WriteClassified(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listFolders returns one owner-scoped page of catalog folders. The owner is
// the resolved caller; parent_id/root narrow the tree, keyword matches the
// folder name and sort is a closed whitelist validated by the capability.
func (h *Handler) listFolders(w http.ResponseWriter, r *http.Request, caller string) {
	query := r.URL.Query()
	page, pageSize, ok := parseAdminPagination(query.Get("page"), query.Get("page_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "page and page_size must be integers")
		return
	}
	rootOnly := false
	switch strings.TrimSpace(query.Get("root")) {
	case "":
	case "true", "1":
		rootOnly = true
	case "false", "0":
	default:
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "root must be true or false")
		return
	}
	filter := api.AssetFolderFilter{
		OwnerUserID: caller,
		ParentID:    strings.TrimSpace(query.Get("parent_id")),
		RootOnly:    rootOnly,
		Keyword:     strings.TrimSpace(query.Get("keyword")),
		Sort:        strings.TrimSpace(query.Get("sort")),
		Page:        page,
		PageSize:    pageSize,
	}
	pageResult, err := h.catalog.ListFolders(r.Context(), caller, filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":     pageResult.Items,
		"total":     pageResult.Total,
		"page":      pageResult.Page,
		"page_size": pageResult.PageSize,
	})
}

// adminStorageStats returns the aggregate resource and outbox counters.
func (h *Handler) adminStorageStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.admin.StorageStats(r.Context())
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stats": stats})
}

// adminListOffloadJobs returns one ordered page of offload outbox jobs for the
// admin operational read surface, filtered by status and paginated like the
// other admin listings.
func (h *Handler) adminListOffloadJobs(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseJobFilter(w, r)
	if !ok {
		return
	}
	pageResult, err := h.admin.ListOffloadJobs(r.Context(), filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":     pageResult.Items,
		"total":     pageResult.Total,
		"page":      pageResult.Page,
		"page_size": pageResult.PageSize,
	})
}

// adminListDeletionJobs returns one ordered page of deletion outbox jobs for the
// admin operational read surface, filtered by status and paginated like the
// other admin listings.
func (h *Handler) adminListDeletionJobs(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseJobFilter(w, r)
	if !ok {
		return
	}
	pageResult, err := h.admin.ListDeletionJobs(r.Context(), filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":     pageResult.Items,
		"total":     pageResult.Total,
		"page":      pageResult.Page,
		"page_size": pageResult.PageSize,
	})
}

// parseJobFilter reads the shared outbox listing filter: status (empty matches
// every job) and the clamped pagination parameters. A malformed page/page_size
// is a 400 before the port is called.
func parseJobFilter(w http.ResponseWriter, r *http.Request) (api.JobFilter, bool) {
	page, pageSize, ok := parseAdminPagination(r.URL.Query().Get("page"), r.URL.Query().Get("page_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "page and page_size must be integers in range")
		return api.JobFilter{}, false
	}
	return api.JobFilter{Status: strings.TrimSpace(r.URL.Query().Get("status")), Page: page, PageSize: pageSize}, true
}

type adminDeleteRequest struct {
	ResourceIDs []string `json:"resource_ids"`
}

// adminDeleteResources resolves each resource ID across users and runs the
// existing deletion arbitration. An empty list is a 400 invalid input; the
// merged result reports deleted, referenced and failed resources.
func (h *Handler) adminDeleteResources(w http.ResponseWriter, r *http.Request) {
	var body adminDeleteRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if len(body.ResourceIDs) == 0 {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "resource_ids must not be empty")
		return
	}
	result, err := h.admin.DeleteResourcesAsAdmin(r.Context(), body.ResourceIDs)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	// The summary keeps the first four reference details; the full count stays
	// in ReferenceTotal for the panel's "and N more" affordance.
	if len(result.References) > 4 {
		result.References = result.References[:4]
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": result})
}

// adminSalvage re-seals an upstream object into the asset store as the live
// administrator. The actor comes from the admin gate, never from the body; the
// capability owns the scheme, size, kind and owner validation and the idempotent
// reference-key replay.
func (h *Handler) adminSalvage(w http.ResponseWriter, r *http.Request, actor string) {
	var body struct {
		SourceURL    string `json:"source_url"`
		Bytes        []byte `json:"bytes"`
		OwnerUserID  string `json:"owner_user_id"`
		Kind         string `json:"kind"`
		ReferenceKey string `json:"reference_key"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.admin.AdminSalvage(r.Context(), actor, api.SalvageRequest{
		SourceURL:    body.SourceURL,
		Bytes:        body.Bytes,
		OwnerUserID:  body.OwnerUserID,
		Kind:         body.Kind,
		ReferenceKey: body.ReferenceKey,
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"resource": result.Resource, "existing": result.Existing})
}

// adminStorageProbe runs the backing-store write → read-back → delete self-check
// and reports the verdict. The probe object is removed by the capability, so no
// test residue persists in the store. A backing-store failure is classified and
// mapped by WriteClassified; a read-back mismatch arrives as OK=false.
func (h *Handler) adminStorageProbe(w http.ResponseWriter, r *http.Request) {
	probe, err := h.admin.TestPlatformStorage(r.Context())
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"probe": probe})
}

// maxAdminRangeBytes bounds one admin file range response: a Range request
// never streams more than 16 MiB in one bounded read.
const maxAdminRangeBytes = 16 << 20

// serveAdminResourceFile serves the stored bytes of one resource across users
// for the admin preview: GET /assets/admin/resources/{id}/file. The resource
// row and reader come from ReadResourceStreamAsAdmin; the surface sets the
// content type, an RFC 5987 disposition and a bounded Range response
// (206 / 416). A missing or failed backing read is classified by the
// capability. The whole object is opened once; a range response copies only the
// requested section from the reader, never an io.ReadAll whole body.
func (h *Handler) serveAdminResourceFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	remainder := strings.TrimPrefix(r.URL.Path, "/assets/admin/resources/")
	parts := strings.Split(remainder, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "file" {
		h.routeNotFound(w)
		return
	}
	mode := "file"
	if r.URL.Query().Get("playback") == "1" {
		mode = "playback"
	}
	resource, reader, total, err := h.admin.ReadResourceStreamAsAdmin(r.Context(), parts[0], mode, 0, 0)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	defer reader.Close()

	contentType := adminResourceContentType(resource)
	filename := adminResourceFileName(resource)
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", access.ContentDisposition(disposition, filename))
	w.Header().Set("Accept-Ranges", "bytes")

	rangeHeader := strings.TrimSpace(r.Header.Get("Range"))
	if rangeHeader == "" || total < 0 {
		if total >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, reader)
		return
	}
	start, length, ok := access.ParseRange(rangeHeader, total)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if length == 0 {
		length = total - start
	}
	if length > maxAdminRangeBytes {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	end := start + length - 1
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.WriteHeader(http.StatusPartialContent)
	if _, err := io.CopyN(io.Discard, reader, start); err != nil {
		return
	}
	_, _ = io.CopyN(w, reader, length)
}

// adminListMigrations returns one ordered page of storage migration jobs,
// filtered by status/resource/source/target location and the clamped page.
func (h *Handler) adminListMigrations(w http.ResponseWriter, r *http.Request) {
	if h.migration == nil {
		WriteClassified(w, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable))
		return
	}
	pageNo, pageSize, ok := parseAdminPagination(r.URL.Query().Get("page"), r.URL.Query().Get("page_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "page and page_size must be integers in range")
		return
	}
	page, err := h.migration.ListMigrationJobs(r.Context(), api.MigrationFilter{
		Status:           strings.TrimSpace(r.URL.Query().Get("status")),
		ResourceID:       strings.TrimSpace(r.URL.Query().Get("resource_id")),
		SourceLocationID: strings.TrimSpace(r.URL.Query().Get("source_location_id")),
		TargetLocationID: strings.TrimSpace(r.URL.Query().Get("target_location_id")),
		Page:             pageNo,
		PageSize:         pageSize,
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"page": page})
}

// adminBackfillMigrations enqueues pending migration jobs for the still-
// unmigrated candidates of the requested target location. The request body
// carries the target snapshot id and an optional batch limit.
func (h *Handler) adminBackfillMigrations(w http.ResponseWriter, r *http.Request) {
	if h.migration == nil {
		WriteClassified(w, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable))
		return
	}
	var body struct {
		TargetLocationID string `json:"target_location_id"`
		Limit            int    `json:"limit"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	target := strings.TrimSpace(body.TargetLocationID)
	if target == "" {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "target_location_id is required")
		return
	}
	enqueued, skipped, err := h.migration.BackfillMigration(r.Context(), target, body.Limit)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"enqueued": enqueued, "skipped": skipped})
}

// serveAdminMigrationRetry routes POST /assets/admin/migrations/{id}/retry: it
// resets one terminal failed job back to pending. An unknown id or a non-failed
// job is classified by the capability; method mismatch is 405 and an unknown
// path shape is 404.
func (h *Handler) serveAdminMigrationRetry(w http.ResponseWriter, r *http.Request) {
	remainder := strings.TrimPrefix(r.URL.Path, "/assets/admin/migrations/")
	parts := strings.Split(remainder, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "retry" {
		h.routeNotFound(w)
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if h.migration == nil {
		WriteClassified(w, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable))
		return
	}
	if err := h.migration.RetryMigration(r.Context(), parts[0]); err != nil {
		WriteClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"retried": parts[0]})
}

// adminResourceContentType derives the Content-Type from the stored object
// key extension; without a recognisable extension the resource kind is not a
// trustworthy MIME source, so it stays application/octet-stream rather than a
// hard-coded guess.
func adminResourceContentType(resource api.Resource) string {
	ext := strings.ToLower(strings.TrimPrefix(pathExtension(resource.ObjectKey), "."))
	switch ext {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	case "mp4":
		return "video/mp4"
	case "webm":
		return "video/webm"
	case "mp3":
		return "audio/mpeg"
	case "wav":
		return "audio/wav"
	case "m4a", "aac":
		return "audio/mp4"
	}
	return "application/octet-stream"
}

// adminResourceFileName names the downloaded/preview file: the object key
// basename wins, the resource id is the fallback. Quotes and separators are
// stripped so the disposition header stays safe.
func adminResourceFileName(resource api.Resource) string {
	base := pathBase(resource.ObjectKey)
	if base == "" {
		base = resource.ID
	}
	return strings.NewReplacer(`"`, "", `\`, "", "/", "", "\r", "", "\n", "").Replace(base)
}

func pathBase(key string) string {
	key = strings.TrimPrefix(key, "/")
	if i := strings.LastIndex(key, "/"); i >= 0 {
		key = key[i+1:]
	}
	return key
}

func pathExtension(key string) string {
	base := pathBase(key)
	if i := strings.LastIndex(base, "."); i > 0 {
		return base[i:]
	}
	return ""
}

// parseAdminPagination parses the optional page and page_size query integers.
// An empty value selects the default; page is clamped to >= 1 and page_size to
// 1..100. A non-integer value reports ok=false.
func parseAdminPagination(rawPage, rawSize string) (int, int, bool) {
	page, pageSize, ok := httpx.ParsePageParams(rawPage, rawSize, 1, 20)
	if !ok {
		return 0, 0, false
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize, true
}

// adminSweep triggers one existing outbox sweep as the live administrator. The
// limit is optional (zero or absent lets the capability use its claim batch).
func (h *Handler) adminSweep(w http.ResponseWriter, r *http.Request, actor, name string, sweep func(context.Context, string, int) (int, error)) {
	var body adminLimitRequest
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	if body.Limit < 0 {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "limit must be >= 0")
		return
	}
	processed, err := sweep(r.Context(), actor, body.Limit)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	// Each sweep reports its own counter name: retried / drained / processed.
	httpx.WriteJSON(w, http.StatusOK, map[string]any{sweepCounterName(name): processed})
}

func sweepCounterName(name string) string {
	switch name {
	case "deletions":
		return "retried"
	case "offload":
		return "drained"
	default:
		return "processed"
	}
}

// decodeJSON strictly decodes one JSON value (unknown fields rejected, single
// value, 1 MiB cap) into target.
func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxJSONBody); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body must contain one JSON value")
		} else {
			writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body is not valid JSON")
		}
		return false
	}
	return true
}

// decodeOptionalJSON is decodeJSON for endpoints whose body may be omitted.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxJSONBody); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body must contain one JSON value")
			return false
		}
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body is not valid JSON")
		return false
	}
	return true
}

// readRawBody reads at most limit bytes and reports when the body exceeded it.
func readRawBody(r *http.Request, limit int64) (data []byte, tooLarge bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return nil, true, nil
	}
	return data, false, nil
}

// validUploadKey bounds the client-chosen upload identity to a safe object-key
// segment: the capability derives objects/<user>/<upload_key>, so a slash, a
// ".." or any non-ASCII byte must not reach the object store from HTTP.
func validUploadKey(key string) bool {
	if key == "" || len(key) > maxUploadKeyLength || strings.Contains(key, "..") {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
			continue
		default:
			return false
		}
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "assets.method", "method not allowed")
}
