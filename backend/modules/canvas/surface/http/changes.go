package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"bashart/backend/foundation/sseframe"
	"bashart/backend/modules/canvas/api"
)

// changes serves GET /api/canvases/{id}/changes as a Server-Sent Events stream
// of installed changes. The stream carries one SSE frame per applied command
// (event name "change", id = the opaque cursor of the frame's revision) plus
// empty-ops watermark frames once a subscription has caught up to head.
//
// Resume: the query parameter `after` wins over the `Last-Event-ID` header
// (the browser replays the id of the last frame it received). An absent cursor
// starts at head and only streams new changes. An unparsable or ahead cursor
// is answered with JSON 400 invalid_command / subcode=cursor_invalid before any
// SSE header is written, so the client explicitly chooses to cold-start.
//
// No business rule lives here: replay, head detection and authorization are
// the Subscribe façade's; this adapter only negotiates the cursor and encodes
// frames.
func (h *Handler) changes(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	cur := api.Cursor(strings.TrimSpace(r.URL.Query().Get("after")))
	if cur == "" {
		cur = api.Cursor(strings.TrimSpace(r.Header.Get("Last-Event-ID")))
	}
	stream, err := h.subscribe.Changes(r.Context(), p, canvasID, cur)
	if err != nil {
		writeClassified(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "canvas.internal", "", "streaming unsupported")
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return
	}
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case change, open := <-stream:
			if !open {
				return
			}
			data, err := json.Marshal(change)
			if err != nil {
				return
			}
			if err := controller.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return
			}
			if err := sseframe.Write(w, sseframe.Event{ID: string(change.Cursor), Name: "change", Data: data}); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
