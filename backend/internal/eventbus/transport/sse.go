// Package transport serves event bus subscriptions over HTTP and WebSocket.
package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"yingce/backend/internal/eventbus/bus"
	"yingce/backend/internal/eventbus/contract"
	"yingce/backend/internal/eventbus/frame"
)

const sseMaxReplayEnvelopes = 8192

var errSSEReplayPagination = errors.New("eventbus: replay pagination did not converge")

// ParseCursor reads ?after= and Last-Event-ID under the supplied explicit
// policy. Invalid cursors must be rejected before SSE headers are written.
func ParseCursor(r *http.Request, policy contract.CursorMergePolicy) (contract.Cursor, error) {
	if r == nil {
		return "", contract.ErrInvalidCursor
	}
	query := ""
	if r.URL != nil {
		query = r.URL.Query().Get(frame.SSECursorQuery)
	}
	return contract.MergeCursor(query, r.Header.Get(frame.SSECursorHeader), policy)
}

// SSEConfig configures the generic SSE transport. The scope itself is supplied
// by the domain handler after it has authenticated the request.
type SSEConfig struct {
	Heartbeat   time.Duration // default 15s
	Retry       time.Duration // written once as retry:; 0 omits it
	MergePolicy contract.CursorMergePolicy
	Replay      bus.ReplaySource // optional
	ReplayLimit int              // default 256
}

// SSEHandler is a transport primitive. It performs no authentication and never
// interprets payloads or event types.
type SSEHandler struct {
	subscriber bus.Subscriber
	config     SSEConfig
}

// NewSSEHandler applies the documented defaults.
func NewSSEHandler(subscriber bus.Subscriber, config SSEConfig) *SSEHandler {
	if config.Heartbeat <= 0 {
		config.Heartbeat = frame.DefaultSSEHeartbeatInterval
	}
	if config.ReplayLimit <= 0 {
		config.ReplayLimit = bus.DefaultReplayQueryLimit
	}
	return &SSEHandler{subscriber: subscriber, config: config}
}

// Serve streams one scope over SSE. Subscribe happens before Replay so events
// published between those two steps are buffered rather than lost. Replay is
// paginated to completion before headers are written, so a pagination failure
// can still be reported as an HTTP error instead of silently truncating history.
func (h *SSEHandler) Serve(w http.ResponseWriter, r *http.Request, scope contract.Scope) {
	if h == nil || w == nil || r == nil {
		return
	}
	cursor, err := ParseCursor(r, h.config.MergePolicy)
	if err != nil {
		http.Error(w, "invalid cursor", http.StatusBadRequest)
		return
	}
	if h.subscriber == nil || !scope.Valid() {
		http.Error(w, "event stream unavailable", http.StatusInternalServerError)
		return
	}
	subscription, err := h.subscriber.Subscribe(r.Context(), scope, cursor)
	if err != nil || subscription == nil {
		http.Error(w, "event stream unavailable", http.StatusInternalServerError)
		return
	}
	defer subscription.Close()

	replayed, err := h.collectReplay(r.Context(), scope, cursor)
	if err != nil {
		http.Error(w, "event stream unavailable", http.StatusInternalServerError)
		return
	}

	writeSSEHeaders(w)
	writer := frame.NewSSEWriter(w)
	if _, err := writer.Write([]byte(": connected\n\n")); err != nil {
		return
	}
	if h.config.Retry > 0 {
		if err := writer.WriteFrame(frame.SSEFrame{Retry: h.config.Retry}); err != nil {
			return
		}
	}
	dedup := bus.NewDedupWindow(len(replayed) + bus.DefaultSubscriptionBuffer)
	for _, envelope := range replayed {
		if !dedup.Accept(envelopeDedupKey(envelope)) {
			continue
		}
		if err := writeEnvelope(writer, envelope); err != nil {
			return
		}
	}
	h.stream(r.Context(), writer, subscription, dedup)
}

// collectReplay follows pages until Replay returns fewer than the page size.
// A non-advancing cursor or an oversized total is an explicit failure, not a
// silent truncation.
func (h *SSEHandler) collectReplay(ctx context.Context, scope contract.Scope, after contract.Cursor) ([]contract.Envelope, error) {
	if h.config.Replay == nil {
		return nil, nil
	}
	limit := h.config.ReplayLimit
	current := after
	replayed := make([]contract.Envelope, 0, min(limit, bus.DefaultReplayQueryLimit))
	for {
		page, err := h.config.Replay.Replay(ctx, scope, current, limit)
		if err != nil {
			return nil, err
		}
		if len(page) > limit || len(replayed)+len(page) > sseMaxReplayEnvelopes {
			return nil, errSSEReplayPagination
		}
		replayed = append(replayed, page...)
		if len(page) < limit {
			return replayed, nil
		}
		next := contract.CursorForEnvelope(page[len(page)-1])
		if next == "" || next == current {
			return nil, errSSEReplayPagination
		}
		current = next
	}
}

func writeSSEHeaders(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}

func (h *SSEHandler) stream(ctx context.Context, writer *frame.SSEWriter, subscription *bus.Subscription, dedup *bus.DedupWindow) {
	heartbeat := time.NewTicker(h.config.Heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-subscription.Done():
			return
		case <-heartbeat.C:
			if err := writer.WriteHeartbeat(); err != nil {
				return
			}
		case envelope, ok := <-subscription.Events():
			if !ok {
				return
			}
			if !dedup.Accept(envelopeDedupKey(envelope)) {
				continue
			}
			if err := writeEnvelope(writer, envelope); err != nil {
				return
			}
		}
	}
}

func writeEnvelope(writer *frame.SSEWriter, envelope contract.Envelope) error {
	data, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	return writer.WriteFrame(frame.SSEFrame{
		ID:    contract.CursorForEnvelope(envelope),
		Event: envelope.Type,
		Data:  data,
	})
}

// envelopeDedupKey prefers the stable envelope ID and falls back to the numeric
// sequence. Empty keys cannot be deduplicated and DedupWindow accepts them.
func envelopeDedupKey(envelope contract.Envelope) string {
	if envelope.ID != "" {
		return "id:" + envelope.ID
	}
	if envelope.Seq > 0 {
		return "seq:" + strconv.FormatInt(envelope.Seq, 10)
	}
	return ""
}
