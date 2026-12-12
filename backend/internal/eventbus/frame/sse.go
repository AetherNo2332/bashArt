// Package frame implements the SSE wire format and synchronized HTTP writes.
package frame

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"yingce/backend/internal/eventbus/contract"
)

const (
	DefaultSSEHeartbeatInterval = 15 * time.Second
	SSEHeartbeatFrame           = ": heartbeat\n\n"
	SSEWriteTimeout             = 10 * time.Second
	SSECursorQuery              = "after"
	SSECursorHeader             = "Last-Event-ID"
)

var errNilSSEWriter = errors.New("eventbus: nil sse writer")

// SSEFrame is one text/event-stream frame. Data lines are emitted verbatim,
// one data: prefix per line.
type SSEFrame struct {
	ID    contract.Cursor // emitted only when non-empty
	Event string          // emitted only when non-empty
	Data  []byte          // may span lines; each line gets a data: prefix
	Retry time.Duration   // emitted in milliseconds when > 0
}

// WriteSSE serializes a frame and its terminating blank line.
func WriteSSE(w io.Writer, frame SSEFrame) error {
	if w == nil {
		return errNilSSEWriter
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

// SSEWriter writes and flushes one HTTP response. Share one instance across
// writers, route all body writes through it, and finish writing before the
// handler returns. The caller owns response headers and heartbeat scheduling.
type SSEWriter struct {
	mu         sync.Mutex
	writer     http.ResponseWriter
	controller *http.ResponseController
}

// NewSSEWriter wraps the response without committing headers or writing bytes.
func NewSSEWriter(w http.ResponseWriter) *SSEWriter {
	return &SSEWriter{writer: w, controller: http.NewResponseController(w)}
}

// Write passes bytes through unchanged and flushes them on success. If flush
// fails, n still reports the bytes written. A successful write must not be
// retried after a flush error.
func (w *SSEWriter) Write(p []byte) (n int, err error) {
	err = w.withWriteDeadline(func() error {
		var writeErr error
		n, writeErr = w.writer.Write(p)
		if writeErr != nil {
			return writeErr
		}
		if n != len(p) {
			return io.ErrShortWrite
		}
		return w.flush()
	})
	return n, err
}

// WriteFrame serializes and flushes one SSE frame, using WriteSSE's wire format.
// The caller supplies single-line ID and Event values.
func (w *SSEWriter) WriteFrame(frame SSEFrame) error {
	return WriteSSE(w, frame)
}

// WriteJSON marshals value and flushes one frame with the supplied id. Streams
// that carry a JSON payload share this entry point so framing, the write
// deadline and the flush stay in one place.
func (w *SSEWriter) WriteJSON(id contract.Cursor, event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return w.WriteFrame(SSEFrame{ID: id, Event: event, Data: data})
}

// WriteJSONSequence is WriteJSON for an optional numeric replay sequence.
func (w *SSEWriter) WriteJSONSequence(sequence int64, event string, value any) error {
	return w.WriteJSON(NumericCursor(sequence), event, value)
}

// WriteHeartbeat writes the standard SSE comment. For an upstream SSE relay,
// call it only at a complete frame boundary to preserve the upstream protocol.
func (w *SSEWriter) WriteHeartbeat() error {
	_, err := w.Write([]byte(SSEHeartbeatFrame))
	return err
}

// Flush flushes pending headers and body bytes through the same write lock and
// deadline as Write. Writers without Flush support are allowed.
func (w *SSEWriter) Flush() error {
	return w.withWriteDeadline(w.flush)
}

func (w *SSEWriter) flush() error {
	err := w.controller.Flush()
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

func (w *SSEWriter) withWriteDeadline(write func() error) (err error) {
	if w == nil || w.writer == nil {
		return errNilSSEWriter
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	deadlineErr := w.controller.SetWriteDeadline(time.Now().Add(SSEWriteTimeout))
	if errors.Is(deadlineErr, http.ErrNotSupported) {
		return write()
	}
	defer func() {
		clearErr := w.controller.SetWriteDeadline(time.Time{})
		if err == nil {
			err = clearErr
		}
	}()
	if deadlineErr != nil {
		return deadlineErr
	}
	return write()
}
