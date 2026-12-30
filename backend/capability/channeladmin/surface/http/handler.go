// Package http is the administrative HTTP surface for system channels. Every
// request is authorized before any directory or admin method is called.
package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/transfer"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/httpx"
)

const (
	maxBody     = 1 << 20
	maxTransfer = 8 << 20 // import envelopes can carry many channels/models/tiers
)

// Deps is the surface dependency statement. Authorize is supplied by the
// composition root from identity and must reject non-administrators.
type Deps struct {
	Directory api.Directory
	Admin     api.Admin
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves /admin/channels, /admin/channel-models and /admin/price-tiers.
type Handler struct {
	directory api.Directory
	admin     api.Admin
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates every dependency.
func New(deps Deps) (*Handler, error) {
	if deps.Directory == nil || deps.Admin == nil || deps.Authorize == nil {
		return nil, errors.New("channeladmin/http: Directory, Admin and Authorize are required")
	}
	return &Handler{directory: deps.Directory, admin: deps.Admin, authorize: deps.Authorize}, nil
}

// ServeHTTP dispatches the small admin surface.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "channeladmin.forbidden", "administrator authorization is required")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/admin/channels" && r.Method == http.MethodGet:
		items, err := h.directory.Channels(r.Context(), api.ScopeSystem, r.URL.Query().Get("include_disabled") == "true")
		writeResult(w, items, err)
	case path == "/admin/channels" && r.Method == http.MethodPost:
		var body api.ChannelWrite
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.CreateChannel(r.Context(), actor, body)
		writeResultStatus(w, http.StatusCreated, item, err)
	// The exact reorder route must precede the generic /admin/channels/{id}
	// branch; otherwise a PUT would be treated as updating a channel named
	// "reorder" and the reorder handler would never run.
	case path == "/admin/channels/reorder":
		if r.Method != http.MethodPut {
			methodNotAllowed(w, "PUT")
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if !decode(w, r, &body) {
			return
		}
		writeResult(w, api.OperationStatusResult{Status: "reordered"}, h.admin.ReorderChannels(r.Context(), actor, body.IDs))
	// Configuration transfer endpoints must precede the generic /admin/channels/{id}
	// branch. GET /admin/channels/export returns a credential-free envelope;
	// POST /admin/channels/import upserts one.
	case path == "/admin/channels/export":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		var ids []string
		if raw := r.URL.Query().Get("ids"); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				if part = strings.TrimSpace(part); part != "" {
					ids = append(ids, part)
				}
			}
		}
		file, err := h.admin.ExportChannels(r.Context(), actor, ids)
		writeResult(w, file, err)
	case path == "/admin/channels/import":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		// Read the bounded raw envelope and hand it to the transfer codec: the
		// strict generic JSON decoder rejects legacy structured fields and
		// reports only "invalid JSON body", hiding the actual reason.
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTransfer))
		if err != nil {
			if httpx.IsTooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, "channeladmin.body", "import file is too large (max 8 MiB)")
				return
			}
			writeError(w, http.StatusBadRequest, "channeladmin.json", "failed to read import file")
			return
		}
		codec, err := transfer.New(transfer.Deps{})
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		file, err := codec.Decode(raw)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		result, err := h.admin.ImportChannels(r.Context(), actor, file)
		writeResult(w, result, err)
	case strings.HasPrefix(path, "/admin/channels/") && strings.HasSuffix(path, "/concurrency") && r.Method == http.MethodPut:
		id := segment(path, "/admin/channels/", "/concurrency")
		var body struct {
			Limit int `json:"limit"`
		}
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.UpdateConcurrencyLimit(r.Context(), actor, id, body.Limit)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/channels/") && strings.HasSuffix(path, "/models"):
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		rest := strings.TrimPrefix(path, "/admin/channels/")
		id := strings.TrimSuffix(rest, "/models")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		items, err := h.directory.ChannelModels(r.Context(), id, true)
		writeResult(w, items, err)
	case strings.HasPrefix(path, "/admin/channels/") && strings.HasSuffix(path, "/duplicate"):
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		rest := strings.TrimPrefix(path, "/admin/channels/")
		id := strings.TrimSuffix(rest, "/duplicate")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		item, err := h.admin.DuplicateChannel(r.Context(), actor, id)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/channels/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		id := strings.TrimPrefix(path, "/admin/channels/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		if r.Method == http.MethodDelete {
			writeResult(w, api.OperationStatusResult{Status: "deleted"}, h.admin.DeleteChannel(r.Context(), actor, id))
			return
		}
		var body api.ChannelWrite
		if !decode(w, r, &body) {
			return
		}
		body.ID = id
		item, err := h.admin.UpdateChannel(r.Context(), actor, body)
		writeResult(w, item, err)
	case path == "/admin/channel-models/snapshot" && r.Method == http.MethodGet:
		items, err := h.directory.ChannelModelSnapshot(r.Context(), r.URL.Query().Get("include_disabled") == "true")
		writeResult(w, items, err)
	case path == "/admin/channel-models" && r.Method == http.MethodGet:
		items, err := h.directory.ChannelModelSnapshot(r.Context(), true)
		writeResult(w, items, err)
	case path == "/admin/price-tiers" && r.Method == http.MethodGet:
		channelModelID := strings.TrimSpace(r.URL.Query().Get("channel_model_id"))
		if channelModelID == "" {
			writeError(w, http.StatusBadRequest, "channeladmin.error", "channel_model_id is required")
			return
		}
		items, err := h.directory.PriceTiers(r.Context(), channelModelID, true)
		writeResult(w, items, err)
	case path == "/admin/channel-health":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		items, err := h.directory.ChannelHealth(r.Context())
		writeResult(w, items, err)
	case path == "/admin/channel-models/health":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		items, err := h.directory.ChannelModelHealth(r.Context(), r.URL.Query().Get("channel_id"))
		writeResult(w, items, err)
	case strings.HasPrefix(path, "/admin/channels/") && strings.HasSuffix(path, "/upstream-fetch") && r.Method == http.MethodPost:
		id := segment(path, "/admin/channels/", "/upstream-fetch")
		items, err := h.admin.FetchUpstreamModels(r.Context(), actor, id)
		writeResult(w, items, err)
	case strings.HasPrefix(path, "/admin/channels/") && strings.HasSuffix(path, "/upstream-import") && r.Method == http.MethodPost:
		id := segment(path, "/admin/channels/", "/upstream-import")
		var body struct {
			Candidates []api.UpstreamModelCandidate `json:"candidates"`
		}
		if !decode(w, r, &body) {
			return
		}
		items, err := h.admin.ImportUpstreamModels(r.Context(), actor, id, body.Candidates)
		writeResult(w, items, err)
	case path == "/admin/channel-models/batch-delete":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		var body api.ChannelModelBatchDeleteRequest
		if !decode(w, r, &body) {
			return
		}
		updated, err := h.admin.BatchDeleteChannelModels(r.Context(), actor, body.IDs)
		writeResult(w, api.ChannelModelBatchResult{Updated: updated}, err)
	case path == "/admin/channel-models/batch-reprice":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		var body api.ChannelModelBatchRepriceRequest
		if !decode(w, r, &body) {
			return
		}
		updated, err := h.admin.BatchRepriceChannelModels(r.Context(), actor, body)
		writeResult(w, api.ChannelModelBatchResult{Updated: updated}, err)
	case path == "/admin/channel-models/batch-protocol":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		var body api.ChannelModelBatchProtocolRequest
		if !decode(w, r, &body) {
			return
		}
		updated, err := h.admin.BatchUpdateChannelModelProtocol(r.Context(), actor, body)
		writeResult(w, api.ChannelModelBatchResult{Updated: updated}, err)
	case path == "/admin/channel-models/reorder":
		if r.Method != http.MethodPut {
			methodNotAllowed(w, "PUT")
			return
		}
		var body struct {
			ChannelID string   `json:"channel_id"`
			IDs       []string `json:"ids"`
		}
		if !decode(w, r, &body) {
			return
		}
		writeResult(w, api.OperationStatusResult{Status: "reordered"}, h.admin.ReorderChannelModels(r.Context(), actor, body.ChannelID, body.IDs))
	case strings.HasPrefix(path, "/admin/channel-models/") && strings.HasSuffix(path, "/probe") && r.Method == http.MethodPost:
		id := segment(path, "/admin/channel-models/", "/probe")
		result, err := h.admin.TestChannelModel(r.Context(), actor, id)
		writeResult(w, result, err)
	case strings.HasPrefix(path, "/admin/channel-models/") && strings.HasSuffix(path, "/toggle") && r.Method == http.MethodPost:
		id := segment(path, "/admin/channel-models/", "/toggle")
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.ToggleChannelModel(r.Context(), actor, id, body.Enabled)
		writeResult(w, item, err)
	case path == "/admin/channel-models" && r.Method == http.MethodPost:
		var body api.ChannelModelWrite
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.SaveChannelModel(r.Context(), actor, body)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/channel-models/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/admin/channel-models/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		writeResult(w, api.OperationStatusResult{Status: "deleted"}, h.admin.DeleteChannelModel(r.Context(), actor, id))
	case path == "/admin/price-tiers" && r.Method == http.MethodPost:
		var body api.PriceTier
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.SavePriceTier(r.Context(), actor, body)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/price-tiers/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/admin/price-tiers/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		writeResult(w, api.OperationStatusResult{Status: "deleted"}, h.admin.DeletePriceTier(r.Context(), actor, id))
	case path == "/admin/channels" || path == "/admin/channel-models" || path == "/admin/price-tiers":
		methodNotAllowed(w, "GET, POST, PUT, DELETE")
	default:
		writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "channeladmin.method", "method not allowed")
}

func segment(path, prefix, suffix string) string {
	value := strings.TrimPrefix(path, prefix)
	value = strings.TrimSuffix(value, suffix)
	value, _, _ = strings.Cut(value, "/")
	return value
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeSized(w, r, target, maxBody)
}

func decodeSized(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	if err := httpx.DecodeJSON(w, r, target, limit); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "channeladmin.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "channeladmin.json", "invalid JSON body")
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, value any, err error) {
	writeResultStatus(w, http.StatusOK, value, err)
}

func writeResultStatus(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, api.ErrNotFound):
			code = http.StatusNotFound
		case errors.Is(err, api.ErrScopeForbidden), errors.Is(err, api.ErrSecretRequired):
			code = http.StatusBadRequest
		case errors.Is(err, api.ErrInvalidChannel), errors.Is(err, api.ErrUnsafeURL), errors.Is(err, api.ErrUnsafeProxy),
			errors.Is(err, api.ErrInvalidModel), errors.Is(err, api.ErrInvalidPriceTier), errors.Is(err, api.ErrInvalidCallLog),
			errors.Is(err, api.ErrInvalidTransfer):
			code = http.StatusBadRequest
		case errors.Is(err, api.ErrConflict):
			code = http.StatusConflict
		case errors.Is(err, api.ErrPriceTierNotFound):
			code = http.StatusNotFound
		case errors.Is(err, api.ErrOutboundUnavailable):
			code = http.StatusServiceUnavailable
		// Task-owned recovery/query classification (3B). The recovery write and
		// upstream query seams propagate taskapi sentinels unchanged; these map
		// here by errors.Is, never by message string.
		case errors.Is(err, taskapi.ErrNotFound):
			code = http.StatusNotFound
		case errors.Is(err, taskapi.ErrRecoveryInvalidRequest), errors.Is(err, taskapi.ErrInvalid):
			code = http.StatusBadRequest
		case errors.Is(err, taskapi.ErrRecoveryStateConflict), errors.Is(err, taskapi.ErrRecoveryIdempotencyConflict),
			errors.Is(err, taskapi.ErrMediaRecoveryRefunded):
			code = http.StatusConflict
		case errors.Is(err, taskapi.ErrRecoveryUnavailable):
			code = http.StatusServiceUnavailable
		}
		writeError(w, code, "channeladmin.error", err.Error())
		return
	}
	httpx.WriteJSON(w, status, value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}
