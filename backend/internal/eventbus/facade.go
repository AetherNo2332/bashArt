// Package eventbus provides a composition facade for scoped pub/sub, bounded
// replay, and SSE/WebSocket transport. Envelopes carry opaque domain payloads.
package eventbus

import (
	"context"
	"io"
	"net/http"

	"github.com/coder/websocket"

	"yingce/backend/internal/eventbus/bus"
	"yingce/backend/internal/eventbus/contract"
	"yingce/backend/internal/eventbus/frame"
	"yingce/backend/internal/eventbus/transport"
)

type (
	Scope             = contract.Scope
	Envelope          = contract.Envelope
	Cursor            = contract.Cursor
	CursorMergePolicy = contract.CursorMergePolicy

	SSEFrame  = frame.SSEFrame
	SSEWriter = frame.SSEWriter

	PublishResult    = bus.PublishResult
	Publisher        = bus.Publisher
	Subscriber       = bus.Subscriber
	ReplaySource     = bus.ReplaySource
	EventBus         = bus.EventBus
	Subscription     = bus.Subscription
	MemoryBusOptions = bus.MemoryBusOptions
	MemoryBus        = bus.MemoryBus
	FanoutPublisher  = bus.FanoutPublisher
	FanoutSubscriber = bus.FanoutSubscriber
	RedisFanout      = bus.RedisFanout
	ReplayWindow     = bus.ReplayWindow
	DedupWindow      = bus.DedupWindow

	SSEConfig  = transport.SSEConfig
	SSEHandler = transport.SSEHandler
	WSConfig   = transport.WSConfig
)

const (
	CursorMax         = contract.CursorMax
	CursorHeaderFirst = contract.CursorHeaderFirst

	DefaultSSEHeartbeatInterval = frame.DefaultSSEHeartbeatInterval
	SSEHeartbeatFrame           = frame.SSEHeartbeatFrame
	SSEWriteTimeout             = frame.SSEWriteTimeout
	SSECursorQuery              = frame.SSECursorQuery
	SSECursorHeader             = frame.SSECursorHeader

	DefaultSubscriptionBuffer = bus.DefaultSubscriptionBuffer
	DefaultReplayQueryLimit   = bus.DefaultReplayQueryLimit
)

var (
	ErrInvalidScope        = contract.ErrInvalidScope
	ErrInvalidCursor       = contract.ErrInvalidCursor
	ErrInvalidCursorPolicy = contract.ErrInvalidCursorPolicy

	ErrSubscriberOverflow = bus.ErrSubscriberOverflow
	ErrFanoutUnavailable  = bus.ErrFanoutUnavailable
	ErrReplayGap          = bus.ErrReplayGap
)

func MergeCursor(query, header string, policy CursorMergePolicy) (Cursor, error) {
	return contract.MergeCursor(query, header, policy)
}

func CursorForEnvelope(envelope Envelope) Cursor {
	return contract.CursorForEnvelope(envelope)
}

func ParseCursorNumber(raw string) (int64, bool) {
	return contract.ParseCursorNumber(raw)
}

func WriteSSE(w io.Writer, value SSEFrame) error {
	return frame.WriteSSE(w, value)
}

func NewSSEWriter(w http.ResponseWriter) *SSEWriter {
	return frame.NewSSEWriter(w)
}

func NewMemoryBus(options MemoryBusOptions) *MemoryBus {
	return bus.NewMemoryBus(options)
}

func NewRedisFanout(selfID string, publisher FanoutPublisher, subscriber FanoutSubscriber) *RedisFanout {
	return bus.NewRedisFanout(selfID, publisher, subscriber)
}

func NewReplayWindow(capacity int) *ReplayWindow {
	return bus.NewReplayWindow(capacity)
}

func NewDedupWindow(capacity int) *DedupWindow {
	return bus.NewDedupWindow(capacity)
}

func ParseCursor(r *http.Request, policy CursorMergePolicy) (Cursor, error) {
	return transport.ParseCursor(r, policy)
}

func NewSSEHandler(subscriber Subscriber, config SSEConfig) *SSEHandler {
	return transport.NewSSEHandler(subscriber, config)
}

func ServeWS(ctx context.Context, conn *websocket.Conn, subscription *Subscription, config WSConfig) error {
	return transport.ServeWS(ctx, conn, subscription, config)
}
