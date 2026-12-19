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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/assets"
	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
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
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Resources   api.ResourceManager
	Quota       api.QuotaChecker
	Catalog     api.AssetCatalog
	Media       api.MediaProber
	Maintenance Maintenance
	ReadTokens  ReadTokens
	Admin       AdminResources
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
	quota       api.QuotaChecker
	catalog     api.AssetCatalog
	media       api.MediaProber
	maintenance Maintenance
	readTokens  ReadTokens
	admin       AdminResources
	userID      func(*http.Request) (string, bool)
	adminActor  func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Resources == nil || deps.Quota == nil || deps.Catalog == nil || deps.Media == nil {
		return nil, errors.New("assets/http: Deps.Resources, Deps.Quota, Deps.Catalog and Deps.Media are required")
	}
	if deps.Maintenance == nil || deps.ReadTokens == nil || deps.Admin == nil {
		return nil, errors.New("assets/http: Deps.Maintenance, Deps.ReadTokens and Deps.Admin are required")
	}
	if deps.UserID == nil {
		return nil, errors.New("assets/http: Deps.UserID is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("assets/http: Deps.AdminActor is required")
	}
	return &Handler{
		resources:   deps.Resources,
		quota:       deps.Quota,
		catalog:     deps.Catalog,
		media:       deps.Media,
		maintenance: deps.Maintenance,
		readTokens:  deps.ReadTokens,
		admin:       deps.Admin,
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
	case path == "/assets/quota":
		h.serveCaller(w, r, http.MethodGet, h.quotaStatus)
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
	case path == "/assets/catalog/folders":
		h.serveCaller(w, r, http.MethodPost, h.createFolder)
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
	case strings.HasPrefix(path, "/assets/resources/"):
		resourceID := strings.TrimPrefix(path, "/assets/resources/")
		if resourceID == "" || strings.Contains(resourceID, "/") {
			h.routeNotFound(w)
			return
		}
		h.serveCaller(w, r, http.MethodDelete, func(w http.ResponseWriter, r *http.Request, caller string) {
			h.deleteResource(w, r, caller, resourceID)
		})
	default:
		h.routeNotFound(w)
	}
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
	case path == "/assets/admin/quota":
		h.serveAdmin(w, r, http.MethodGet, h.adminQuota)
	case path == "/assets/admin/grants":
		h.serveAdmin(w, r, http.MethodPost, h.adminGrant)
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
			writeJSON(w, http.StatusOK, map[string]any{"processed": processed})
		})
	case path == "/assets/admin/resources":
		h.serveAdmin(w, r, http.MethodGet, h.adminListResources)
	case path == "/assets/admin/resources/stats":
		h.serveAdmin(w, r, http.MethodGet, h.adminStorageStats)
	case path == "/assets/admin/resources/delete":
		h.serveAdmin(w, r, http.MethodPost, h.adminDeleteResources)
	case path == "/assets/admin/storage/test":
		h.serveAdmin(w, r, http.MethodPost, h.adminStorageProbe)
	case strings.HasPrefix(path, "/assets/admin/resources/"):
		h.serveAdminResourceFile(w, r)
	default:
		h.routeNotFound(w)
	}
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

// quotaStatus returns the authenticated caller's own quota read model. A
// user_id naming another account is refused: self routes never expose or change
// another account, administrator reads go through /assets/admin/quota.
func (h *Handler) quotaStatus(w http.ResponseWriter, r *http.Request, caller string) {
	if requested := strings.TrimSpace(r.URL.Query().Get("user_id")); requested != "" && requested != caller {
		writeError(w, http.StatusForbidden, "assets.forbidden", "a caller may only read its own quota")
		return
	}
	status, err := h.quota.Status(r.Context(), caller)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quota": status})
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
		writeJSON(w, http.StatusOK, map[string]any{"descriptor": descriptor})
	case resourceID != "":
		resolved, err := h.resources.ResolveURL(r.Context(), caller, resourceID, mode)
		if err != nil {
			WriteClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resolved)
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
	writeJSON(w, http.StatusCreated, map[string]any{"reservation": reservation})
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
	writeJSON(w, http.StatusOK, map[string]any{"session": state})
}

type uploadCompleteRequest struct {
	UploadKey string `json:"upload_key"`
	TotalSize int64  `json:"total_size"`
	Kind      string `json:"kind"`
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
	})
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"resource": resource})
}

type registerRequest struct {
	UploadKey string `json:"upload_key"`
	TotalSize int64  `json:"total_size"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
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
	writeJSON(w, http.StatusCreated, map[string]any{"resource": resource})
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
	writeJSON(w, http.StatusOK, map[string]any{"probe": info})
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
		writeJSON(w, http.StatusOK, map[string]any{"result": result})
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
	writeJSON(w, http.StatusCreated, map[string]any{"folder": folder})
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
	writeJSON(w, http.StatusCreated, map[string]any{"asset": asset})
}

func (h *Handler) getAsset(w http.ResponseWriter, r *http.Request, caller, assetID string) {
	asset, err := h.catalog.Get(r.Context(), caller, assetID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset": asset})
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
	writeJSON(w, http.StatusCreated, map[string]any{"version": version})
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
	writeJSON(w, http.StatusCreated, map[string]any{"representation": representation})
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
	writeJSON(w, http.StatusOK, map[string]any{"version": pinned})
}

// adminQuota reads the quota of one account named by an administrator.
func (h *Handler) adminQuota(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID == "" {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "user_id is required")
		return
	}
	status, err := h.quota.Status(r.Context(), userID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quota": status})
}

type adminGrantRequest struct {
	UserID       string `json:"user_id"`
	GrantedBytes *int64 `json:"granted_bytes"`
}

// adminGrant sets the storage grant of one account through the capability's
// single grant write path and answers with the resulting quota read model.
func (h *Handler) adminGrant(w http.ResponseWriter, r *http.Request) {
	var body adminGrantRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	userID := strings.TrimSpace(body.UserID)
	if userID == "" || body.GrantedBytes == nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "user_id and granted_bytes are required")
		return
	}
	if *body.GrantedBytes < 0 {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "granted_bytes must be >= 0")
		return
	}
	if err := h.quota.GrantStorage(r.Context(), userID, *body.GrantedBytes); err != nil {
		WriteClassified(w, err)
		return
	}
	status, err := h.quota.Status(r.Context(), userID)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quota": status})
}

type adminLimitRequest struct {
	Limit int `json:"limit"`
}

// adminListResources returns one page of resources across users, filtered by
// the optional query fields. page defaults to 1 and page_size to 20 (clamped
// 1..100); a non-integer value is a 400 invalid input.
func (h *Handler) adminListResources(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, pageSize, ok := parseAdminPagination(query.Get("page"), query.Get("page_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "assets.invalid_input", "page and page_size must be integers")
		return
	}
	filter := api.AdminResourceFilter{
		UserID:   strings.TrimSpace(query.Get("user_id")),
		Keyword:  strings.TrimSpace(query.Get("keyword")),
		Kind:     strings.TrimSpace(query.Get("kind")),
		Location: strings.TrimSpace(query.Get("location")),
		Page:     page,
		PageSize: pageSize,
	}
	pageResult, err := h.admin.ListResources(r.Context(), filter)
	if err != nil {
		WriteClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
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
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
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
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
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
	writeJSON(w, http.StatusOK, map[string]any{"probe": probe})
}

// serveAdminResourceFile serves the stored bytes of one resource across users
// for the admin preview: GET /assets/admin/resources/{id}/file. The resource
// row and bytes come from ReadResourceAsAdmin; the surface only sets the
// octet-stream content type and length.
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
	resource, data, err := h.admin.ReadResourceAsAdmin(r.Context(), parts[0])
	if err != nil {
		WriteClassified(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	// inline disposition lets the browser preview image/video resources without
	// forcing a download; the resource id names the fallback file.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, resource.ID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// parseAdminPagination parses the optional page and page_size query integers.
// An empty value selects the default; page is clamped to >= 1 and page_size to
// 1..100. A non-integer value reports ok=false.
func parseAdminPagination(rawPage, rawSize string) (int, int, bool) {
	page := 1
	if raw := strings.TrimSpace(rawPage); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, false
		}
		page = parsed
	}
	pageSize := 20
	if raw := strings.TrimSpace(rawSize); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, false
		}
		pageSize = parsed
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
	writeJSON(w, http.StatusOK, map[string]any{sweepCounterName(name): processed})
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
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body is not valid JSON")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body must contain one JSON value")
		return false
	}
	return true
}

// decodeOptionalJSON is decodeJSON for endpoints whose body may be omitted.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body is not valid JSON")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "assets.invalid_request", "request body must contain one JSON value")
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

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
