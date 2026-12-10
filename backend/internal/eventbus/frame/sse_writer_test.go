package frame

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestSSEWriterPreservesWireBytesAndFlushes(t *testing.T) {
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/octet-stream")
	writer := NewSSEWriter(recorder)
	if recorder.Flushed || recorder.Body.Len() != 0 {
		t.Fatal("constructor committed the response")
	}
	if err := writer.Flush(); err != nil || !recorder.Flushed || recorder.Body.Len() != 0 {
		t.Fatalf("headers-only Flush: flushed=%v, body=%q, err=%v", recorder.Flushed, recorder.Body.String(), err)
	}

	raw := []byte("data: {\"text\":\"part\"}\r\n\r\n\x00\xff")
	recorder.Flushed = false
	if n, err := writer.Write(raw); n != len(raw) || err != nil || !recorder.Flushed {
		t.Fatalf("raw Write: n=%d, flushed=%v, err=%v", n, recorder.Flushed, err)
	}
	recorder.Flushed = false
	if err := writer.WriteHeartbeat(); err != nil || !recorder.Flushed {
		t.Fatalf("WriteHeartbeat: flushed=%v, err=%v", recorder.Flushed, err)
	}
	recorder.Flushed = false
	err := writer.WriteFrame(SSEFrame{ID: "42", Event: "delta", Data: []byte("line one\nline two"), Retry: 1500 * time.Millisecond})
	if err != nil || !recorder.Flushed {
		t.Fatalf("WriteFrame: flushed=%v, err=%v", recorder.Flushed, err)
	}

	snapshot := loadSSEContract(t)
	want := string(raw) + snapshot.HeartbeatFrame + snapshot.GoldenFrame
	if got := recorder.Body.String(); got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	if got := recorder.Result().Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
}

func TestSSEWriterClearsDeadline(t *testing.T) {
	failure := errors.New("response writer failure")
	for _, tc := range []struct {
		name       string
		writeErr   error
		flushErr   error
		setErr     error
		clearErr   error
		shortWrite bool
		flushOnly  bool
		wantN      int
		wantErr    error
		wantOps    []string
	}{
		{name: "success", wantN: 1, wantOps: []string{"set", "write", "flush", "clear"}},
		{name: "write failure", writeErr: failure, wantErr: failure, wantOps: []string{"set", "write", "clear"}},
		{name: "short write", shortWrite: true, wantErr: io.ErrShortWrite, wantOps: []string{"set", "write", "clear"}},
		{name: "flush failure", flushErr: failure, wantN: 1, wantErr: failure, wantOps: []string{"set", "write", "flush", "clear"}},
		{name: "headers-only flush failure", flushErr: failure, flushOnly: true, wantErr: failure, wantOps: []string{"set", "flush", "clear"}},
		{name: "set failure", setErr: failure, wantErr: failure, wantOps: []string{"set", "clear"}},
		{name: "clear failure", clearErr: failure, wantN: 1, wantErr: failure, wantOps: []string{"set", "write", "flush", "clear"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := &tracedResponse{
				ResponseWriter: httptest.NewRecorder(),
				writeErr:       tc.writeErr,
				flushErr:       tc.flushErr,
				setErr:         tc.setErr,
				clearErr:       tc.clearErr,
				shortWrite:     tc.shortWrite,
			}
			writer := NewSSEWriter(unwrappingResponse{response})
			started := time.Now()
			var n int
			var err error
			if tc.flushOnly {
				err = writer.Flush()
			} else {
				n, err = writer.Write([]byte("x"))
			}
			if n != tc.wantN || !errors.Is(err, tc.wantErr) {
				t.Fatalf("n=%d, err=%v, want n=%d, err=%v", n, err, tc.wantN, tc.wantErr)
			}
			if !slices.Equal(response.ops, tc.wantOps) {
				t.Fatalf("operations = %v, want %v", response.ops, tc.wantOps)
			}
			if response.deadline.Before(started.Add(SSEWriteTimeout)) || response.deadline.After(time.Now().Add(SSEWriteTimeout)) {
				t.Fatalf("write deadline %v does not use timeout %v", response.deadline, SSEWriteTimeout)
			}
		})
	}
}

func TestSSEWriterSerializesWriteFlushAndDeadline(t *testing.T) {
	response := &tracedResponse{ResponseWriter: httptest.NewRecorder()}
	writer := NewSSEWriter(response)
	var group sync.WaitGroup
	var want []string
	const writers = 16
	for range writers {
		group.Go(func() {
			if err := writer.WriteHeartbeat(); err != nil {
				t.Error(err)
			}
		})
		want = append(want, "set", "write", "flush", "clear")
	}
	group.Wait()
	if !slices.Equal(response.ops, want) {
		t.Fatalf("response operations interleaved: %v", response.ops)
	}
}

type unwrappingResponse struct{ http.ResponseWriter }

func (w unwrappingResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type tracedResponse struct {
	http.ResponseWriter
	mu         sync.Mutex
	ops        []string
	deadline   time.Time
	writeErr   error
	flushErr   error
	setErr     error
	clearErr   error
	shortWrite bool
}

func (w *tracedResponse) SetWriteDeadline(deadline time.Time) error {
	w.mu.Lock()
	if deadline.IsZero() {
		w.ops = append(w.ops, "clear")
		w.mu.Unlock()
		return w.clearErr
	}
	w.deadline = deadline
	w.ops = append(w.ops, "set")
	w.mu.Unlock()
	runtime.Gosched()
	return w.setErr
}

func (w *tracedResponse) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ops = append(w.ops, "write")
	if w.writeErr != nil || w.shortWrite {
		return 0, w.writeErr
	}
	return len(p), nil
}

func (w *tracedResponse) FlushError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ops = append(w.ops, "flush")
	return w.flushErr
}
