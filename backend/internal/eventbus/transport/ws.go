package transport

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"

	"yingce/backend/internal/eventbus/bus"
	"yingce/backend/internal/eventbus/contract"
)

const (
	defaultWSHeartbeat = 15 * time.Second
	defaultWSReadLimit = 32768
	wsWriteTimeout     = 5 * time.Second
)

// WSConfig configures the generic WebSocket write endpoint. The domain handler
// performs authentication and websocket.Accept before calling ServeWS.
type WSConfig struct {
	Heartbeat  time.Duration                       // default 15s
	ReadLimit  int64                               // default 32768
	ShouldSend func(contract.Envelope) bool        // nil sends everything
	OnMessage  func(context.Context, []byte) error // nil discards client messages
}

// ServeWS streams one subscription over an accepted WebSocket connection. It
// owns the ping/JSON heartbeat, the read loop, and teardown in both directions.
func ServeWS(ctx context.Context, conn *websocket.Conn, subscription *bus.Subscription, config WSConfig) error {
	if conn == nil || subscription == nil {
		return errors.New("eventbus: websocket session requires connection and subscription")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if config.Heartbeat <= 0 {
		config.Heartbeat = defaultWSHeartbeat
	}
	if config.ReadLimit <= 0 {
		config.ReadLimit = defaultWSReadLimit
	}
	conn.SetReadLimit(config.ReadLimit)

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	go readWSMessages(sessionCtx, conn, cancel, config.OnMessage)
	return writeWSLoop(sessionCtx, conn, subscription, config)
}

// readWSMessages consumes client frames so close frames and errors are noticed.
// A read failure or rejected domain message cancels the whole session.
func readWSMessages(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc, onMessage func(context.Context, []byte) error) {
	for {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			cancel()
			return
		}
		if onMessage == nil {
			continue
		}
		if err := onMessage(ctx, payload); err != nil {
			cancel()
			_ = conn.Close(websocket.StatusPolicyViolation, "message rejected")
			return
		}
	}
}

func writeWSLoop(ctx context.Context, conn *websocket.Conn, subscription *bus.Subscription, config WSConfig) error {
	heartbeat := time.NewTicker(config.Heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-subscription.Done():
			return subscription.Err()
		case envelope, ok := <-subscription.Events():
			if !ok {
				return subscription.Err()
			}
			if config.ShouldSend != nil && !config.ShouldSend(envelope) {
				continue
			}
			payload, err := json.Marshal(envelope)
			if err != nil {
				return err
			}
			if err := writeWSMessage(ctx, conn, payload); err != nil {
				return err
			}
		case <-heartbeat.C:
			if err := pingWS(ctx, conn); err != nil {
				return err
			}
			if err := writeWSMessage(ctx, conn, []byte(`{"type":"heartbeat"}`)); err != nil {
				return err
			}
		}
	}
}

func writeWSMessage(ctx context.Context, conn *websocket.Conn, payload []byte) error {
	writeCtx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	defer cancel()
	return conn.Write(writeCtx, websocket.MessageText, payload)
}

func pingWS(ctx context.Context, conn *websocket.Conn) error {
	pingCtx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	defer cancel()
	return conn.Ping(pingCtx)
}
