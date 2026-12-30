package http

import (
	"errors"
	"io"
	"net/http"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/httpx"
)

// recoveryReady reports whether the recovery/query write seam is wired. A
// missing seam fails closed as unavailable rather than serving a fabricated
// result; the module layer applies the same fail-closed check on its ports.
func (h *CallLogHandler) recoveryReady(w http.ResponseWriter) bool {
	if h.recoveryAdmin == nil {
		writeResult(w, api.CallLogQueryUpstreamResult{}, api.ErrOutboundUnavailable)
		return false
	}
	return true
}

// recoverMedia handles POST /admin/api-logs/{id}/recover-media. The actor comes
// from the admin gate established in ServeHTTP; the body never names an actor.
func (h *CallLogHandler) recoverMedia(w http.ResponseWriter, r *http.Request, actor, logID string) {
	if !h.recoveryReady(w) {
		return
	}
	var body api.CallLogMediaRecoveryRequest
	if !decode(w, r, &body) {
		return
	}
	result, err := h.recoveryAdmin.RecoverMedia(r.Context(), actor, logID, body)
	writeResult(w, result, err)
}

// recoverMediaByURL handles POST /admin/api-logs/{id}/recover-url. The actor
// comes from the admin gate established in ServeHTTP; the body never names an
// actor.
func (h *CallLogHandler) recoverMediaByURL(w http.ResponseWriter, r *http.Request, actor, logID string) {
	if !h.recoveryReady(w) {
		return
	}
	var body api.CallLogRecoverByURLRequest
	if !decode(w, r, &body) {
		return
	}
	result, err := h.recoveryAdmin.RecoverMediaByURL(r.Context(), actor, logID, body)
	writeResult(w, result, err)
}

// recoverBatch handles POST /admin/api-logs/recover-batch. The batch answers
// 200 with one receipt per item; per-item failures never abort the rest.
func (h *CallLogHandler) recoverBatch(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.recoveryReady(w) {
		return
	}
	var body api.CallLogMediaRecoveryBatchRequest
	if !decode(w, r, &body) {
		return
	}
	result, err := h.recoveryAdmin.RecoverMediaBatch(r.Context(), actor, body)
	writeResult(w, result, err)
}

// queryTask handles POST /admin/api-logs/{id}/query-task. The request body is
// optional: an empty body queries the log's stored task_id; a supplied
// provider_request_id is audit/echo context only.
func (h *CallLogHandler) queryTask(w http.ResponseWriter, r *http.Request, actor, logID string) {
	if !h.recoveryReady(w) {
		return
	}
	var body api.CallLogQueryUpstreamRequest
	if !decodeOptional(w, r, &body) {
		return
	}
	result, err := h.recoveryAdmin.AdminQueryUpstreamTask(r.Context(), actor, logID, body)
	writeResult(w, result, err)
}

// queryTaskBatch handles POST /admin/api-logs/query-task-batch. The batch
// answers 200 with one receipt per item; per-item failures never abort the
// rest.
func (h *CallLogHandler) queryTaskBatch(w http.ResponseWriter, r *http.Request, actor string) {
	if !h.recoveryReady(w) {
		return
	}
	var body api.CallLogQueryTaskBatchRequest
	if !decode(w, r, &body) {
		return
	}
	result, err := h.recoveryAdmin.QueryUpstreamTaskBatch(r.Context(), actor, body)
	writeResult(w, result, err)
}

// decodeOptional decodes a JSON body that may be absent. An empty body (io.EOF)
// is accepted as the zero value; any other decode error writes a 400 envelope.
func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := httpx.DecodeJSON(w, r, dst, maxBody)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "channeladmin.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "channeladmin.json", "invalid JSON body")
		return false
	}
	return true
}
