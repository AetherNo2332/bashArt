package handler

import (
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/eventbus/frame"
	"yingce/backend/internal/model"
)

// agentWakeSSE owns the wake cursor and subscription, not the wire format: the
// shared frame writer supplies the deadline, the flush and the byte layout.
type agentWakeSSE struct {
	ctx       *gin.Context
	svc       AgentWakePort
	after     int64
	scope     string
	heartbeat *time.Ticker
	writer    *frame.SSEWriter
}

func agentWakeStream(svc AgentWakePort) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		after, err := frame.ReadHeaderFirstNumericCursor(ctx.Request)
		if err != nil {
			ctx.AbortWithStatus(http.StatusBadRequest)
			return
		}
		ctx.Header("Content-Type", "text/event-stream")
		ctx.Header("Cache-Control", "no-cache")
		ctx.Header("X-Accel-Buffering", "no")
		ctx.Writer.WriteHeader(http.StatusOK)
		ctx.Writer.Flush()
		stream := agentWakeSSE{ctx: ctx, svc: svc, after: after, scope: ctx.GetString("agentWorkerUserID"),
			heartbeat: time.NewTicker(25 * time.Second), writer: frame.NewSSEWriter(ctx.Writer)}
		defer stream.heartbeat.Stop()
		for ctx.Request.Context().Err() == nil {
			events, boundary, ready, unsubscribe := svc.AgentWakeSubscription(stream.scope)
			if events == nil {
				if !stream.poll(ready) {
					return
				}
				continue
			}
			retry := stream.live(events, boundary)
			unsubscribe()
			if !retry {
				return
			}
		}
	}
}

func (stream *agentWakeSSE) poll(ready <-chan struct{}) bool {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := stream.page(math.MaxInt64); err != nil {
			return false
		}
		select {
		case <-stream.ctx.Request.Context().Done():
			return false
		case <-ready:
			return true
		case <-ticker.C:
		case <-stream.heartbeat.C:
			if stream.sendHeartbeat() != nil {
				return false
			}
		}
	}
}

func (stream *agentWakeSSE) live(events <-chan model.AgentWakeEvent, boundary int64) bool {
	for stream.after < boundary && stream.ctx.Request.Context().Err() == nil {
		full, err := stream.page(boundary)
		if err != nil {
			return false
		}
		if !full {
			break
		}
	}
	for {
		select {
		case <-stream.ctx.Request.Context().Done():
			return false
		case event, ok := <-events:
			if !ok {
				return true
			}
			if event.Sequence > stream.after {
				if err := stream.write(event); err != nil {
					return false
				}
			}
		case <-stream.heartbeat.C:
			if stream.sendHeartbeat() != nil {
				return false
			}
		}
	}
}

func (stream *agentWakeSSE) page(boundary int64) (bool, error) {
	events, err := stream.svc.PiWakeEventsForWorker(stream.after, stream.scope)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.Sequence > boundary {
			break
		}
		if err := stream.write(event); err != nil {
			return false, err
		}
	}
	return len(events) == 128 && events[127].Sequence < boundary, nil
}

// write emits one wake event without an event: line; the Worker dispatches on
// the payload kind. The cursor advances only after the frame is flushed, so a
// failed write is retried from the same position.
func (stream *agentWakeSSE) write(event model.AgentWakeEvent) error {
	if err := stream.writer.WriteJSON(frame.SequenceCursor(event.Sequence), "", event); err != nil {
		return err
	}
	stream.after = event.Sequence
	return nil
}

func (stream *agentWakeSSE) sendHeartbeat() error {
	return stream.writer.WriteHeartbeat()
}
