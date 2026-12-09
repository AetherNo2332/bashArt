package handler

import (
	"context"
	"io"
	"sync"
	"time"

	"yingce/backend/internal/eventbus/frame"

	"github.com/gin-gonic/gin"
)

// relaySSE preserves upstream bytes and injects comments only between SSE events.
type relaySSE struct {
	mu        sync.Mutex
	writer    *frame.SSEWriter
	last      time.Time
	atFrame   bool
	lineData  bool
	pendingCR bool
}

func newRelaySSE(c *gin.Context, source io.Reader) (*relaySSE, func()) {
	relay := &relaySSE{writer: frame.NewSSEWriter(c.Writer), last: time.Now(), atFrame: true}
	ctx, cancel := context.WithCancel(c.Request.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := relay.keepAlive(ctx, frame.DefaultSSEHeartbeatInterval); err != nil {
			// Closing a real HTTP response body wakes the relay's blocked read.
			if closer, ok := source.(io.Closer); ok {
				_ = closer.Close()
			}
		}
	}()
	return relay, func() {
		cancel()
		<-done
	}
}

func (r *relaySSE) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writer.Flush()
}

func (r *relaySSE) Write(data []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, err := r.writer.Write(data)
	r.trackBoundary(data[:n])
	r.last = time.Now()
	return n, err
}

func (r *relaySSE) trackBoundary(data []byte) {
	for _, current := range data {
		if r.pendingCR {
			r.pendingCR = false
			r.endLine()
			if current == '\n' {
				continue
			}
		}
		switch current {
		case '\r':
			r.pendingCR = true
		case '\n':
			r.endLine()
		default:
			r.lineData = true
			r.atFrame = false
		}
	}
}

func (r *relaySSE) endLine() {
	r.atFrame = !r.lineData
	r.lineData = false
}

func (r *relaySSE) keepAlive(ctx context.Context, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := r.heartbeat(interval); err != nil {
				return err
			}
		}
	}
}

func (r *relaySSE) heartbeat(interval time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.atFrame || r.pendingCR || time.Since(r.last) < interval {
		return nil
	}
	r.last = time.Now()
	return r.writer.WriteHeartbeat()
}
