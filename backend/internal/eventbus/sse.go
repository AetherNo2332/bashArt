package eventbus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	defaultSSEHeartbeat   = 15 * time.Second
	defaultSSEReplay      = 256
	sseWriteTimeout       = 10 * time.Second
	sseMaxReplayEnvelopes = 8192
)

var errSSEReplayPagination = errors.New("eventbus: replay pagination did not converge")

// SSEFrame is one text/event-stream frame. Data lines are emitted verbatim,
// one data: prefix per line.
type SSEFrame struct {
	ID    Cursor        // emitted only when non-empty
	Event string        // emitted only when non-empty
	Data  []byte        // may span lines; each line gets a data: prefix
	Retry time.Duration // emitted in milliseconds when > 0
}

// WriteSSE serializes a frame and its terminating blank line.
func WriteSSE(w io.Writer, frame SSEFrame) error {
	if w == nil {
		return errors.New("eventbus: nil sse writer")
	}
	var buffer bytes.Buffer
	if frame.ID != "" {
		buffer.WriteString("id: ")
		buffer.WriteString(string(frame.ID))
		buffer.WriteByte('\n')
	}
	if frame.Event != "" {
		buffer.WriteString("event: ")
		buffer.WriteString(frame.Event)
		buffer.WriteByte('\n')
	}
	if frame.Retry > 0 {
		buffer.WriteString("retry: ")
		buffer.WriteString(strconv.FormatInt(frame.Retry.Milliseconds(), 10))
		buffer.WriteByte('\n')
	}
	if len(frame.Data) > 0 {
		for _, line := range bytes.Split(frame.Data, []byte{'\n'}) {
			buffer.WriteString("data: ")
			buffer.Write(line)
			buffer.WriteByte('\n')
		}
	}
	buffer.WriteByte('\n')
	_, err := w.Write(buffer.Bytes())
	return err
}

// ParseCursor reads ?after= and Last-Event-ID under the supplied explicit
// policy. Invalid cursors must be rejected before SSE headers are written.
func ParseCursor(r *http.Request, policy CursorMergePolicy) (Cursor, error) {
	if r == nil {
		return "", ErrInvalidCursor
	}
	query := ""
	if r.URL != nil {
		query = r.URL.Query().Get("after")
	}
	return MergeCursor(query, r.Header.Get("Last-Event-ID"), policy)
}

// SSEConfig configures the generic SSE transport. The scope itself is supplied
// by the domain handler after it has authenticated the request.
type SSEConfig struct {
	Heartbeat   time.Duration // default 15s
	Retry       time.Duration // written once as retry:; 0 omits it
	MergePolicy CursorMergePolicy
	Replay      ReplaySource // optional
	ReplayLimit int          // default 256
}

// SSEHandler is a transport primitive. It performs no authentication and never
// interprets payloads or event types.
type SSEHandler struct {
	subscriber Subscriber
	config     SSEConfig
}

// NewSSEHandler applies the documented defaults.
func NewSSEHandler(subscriber Subscriber, config SSEConfig) *SSEHandler {
	if config.Heartbeat <= 0 {
		config.Heartbeat = defaultSSEHeartbeat
	}
	if config.ReplayLimit <= 0 {
		config.ReplayLimit = defaultSSEReplay
	}
	return &SSEHandler{subscriber: subscriber, config: config}
}

// Serve streams one scope over SSE. Subscribe happens before Replay so events
// published between those two steps are buffered rather than lost. Replay is
// paginated to completion before headers are written, so a pagination failure
// can still be reported as an HTTP error instead of silently truncating history.
func (h *SSEHandler) Serve(w http.ResponseWriter, r *http.Request, scope Scope) {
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
	controller := http.NewResponseController(w)
	if err := h.writeRaw(w, controller, []byte(": connected\n\n")); err != nil {
		return
	}
	if h.config.Retry > 0 {
		if err := h.writeFrame(w, controller, SSEFrame{Retry: h.config.Retry}); err != nil {
			return
		}
	}
	dedup := NewDedupWindow(len(replayed) + defaultSubscriptionBuffer)
	for _, envelope := range replayed {
		if !dedup.Accept(envelopeDedupKey(envelope)) {
			continue
		}
		if err := h.writeEnvelope(w, controller, envelope); err != nil {
			return
		}
	}
	h.stream(w, r, controller, subscription, dedup)
}

// collectReplay follows pages until Replay returns fewer than the page size.
// A non-advancing cursor or an oversized total is an explicit failure, not a
// silent truncation.
func (h *SSEHandler) collectReplay(ctx context.Context, scope Scope, after Cursor) ([]Envelope, error) {
	if h.config.Replay == nil {
		return nil, nil
	}
	limit := h.config.ReplayLimit
	current := after
	replayed := make([]Envelope, 0, min(limit, defaultSSEReplay))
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
		next := CursorForEnvelope(page[len(page)-1])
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

func (h *SSEHandler) stream(w http.ResponseWriter, r *http.Request, controller *http.ResponseController, subscription *Subscription, dedup *DedupWindow) {
	heartbeat := time.NewTicker(h.config.Heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-subscription.Done():
			return
		case <-heartbeat.C:
			if err := h.writeRaw(w, controller, []byte(": heartbeat\n\n")); err != nil {
				return
			}
		case envelope, ok := <-subscription.Events():
			if !ok {
				return
			}
			if !dedup.Accept(envelopeDedupKey(envelope)) {
				continue
			}
			if err := h.writeEnvelope(w, controller, envelope); err != nil {
				return
			}
		}
	}
}

func (h *SSEHandler) writeEnvelope(w http.ResponseWriter, controller *http.ResponseController, envelope Envelope) error {
	data, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	return h.writeFrame(w, controller, SSEFrame{
		ID:    CursorForEnvelope(envelope),
		Event: envelope.Type,
		Data:  data,
	})
}

// writeFrame refreshes the write deadline for each frame and clears it while
// the connection is idle, so a later heartbeat is not rejected by a stale
// deadline.
func (h *SSEHandler) writeFrame(w http.ResponseWriter, controller *http.ResponseController, frame SSEFrame) error {
	if controller != nil {
		_ = controller.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	}
	err := WriteSSE(w, frame)
	if err == nil && controller != nil {
		if flushErr := controller.Flush(); flushErr != nil && !errors.Is(flushErr, http.ErrNotSupported) {
			err = flushErr
		}
	}
	if controller != nil {
		_ = controller.SetWriteDeadline(time.Time{})
	}
	return err
}

func (h *SSEHandler) writeRaw(w http.ResponseWriter, controller *http.ResponseController, payload []byte) error {
	if controller != nil {
		_ = controller.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	}
	_, err := w.Write(payload)
	if err == nil && controller != nil {
		if flushErr := controller.Flush(); flushErr != nil && !errors.Is(flushErr, http.ErrNotSupported) {
			err = flushErr
		}
	}
	if controller != nil {
		_ = controller.SetWriteDeadline(time.Time{})
	}
	return err
}

// envelopeDedupKey prefers the stable envelope ID and falls back to the numeric
// sequence. Empty keys cannot be deduplicated and DedupWindow accepts them.
func envelopeDedupKey(envelope Envelope) string {
	if envelope.ID != "" {
		return "id:" + envelope.ID
	}
	if envelope.Seq > 0 {
		return "seq:" + strconv.FormatInt(envelope.Seq, 10)
	}
	return ""
}
