package wake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"yingce/backend/internal/model"
)

const wakeRecoveryInterval = 5 * time.Second

type subscriber struct {
	scope  string
	events chan model.AgentWakeEvent
}

type Hub struct {
	mu                    sync.Mutex
	repo                  Store
	subscribers           map[*subscriber]struct{}
	ready                 chan struct{}
	online                bool
	watermark             int64
	rowsRead, deliveries  int64
	disconnects, overflow int64
	cancel                context.CancelFunc
	done                  chan struct{}
}

func (hub *Hub) run(ctx context.Context) {
	defer close(hub.done)
	initialized := false
	for ctx.Err() == nil {
		err := hub.listen(ctx, &initialized)
		hub.setOffline()
		if ctx.Err() != nil {
			return
		}
		slog.Warn("agent wake listener fallback", "mode", "poll", "listeners", 0, "disconnects", hub.disconnects, "overflow", hub.overflow, "error_type", fmt.Sprintf("%T", err))
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (hub *Hub) listen(ctx context.Context, initialized *bool) error {
	openCtx, cancel := context.WithTimeout(ctx, wakeRecoveryInterval)
	conn, err := hub.repo.OpenAgentWakeListener(openCtx)
	cancel()
	if err != nil {
		return err
	}
	if nilWakePort(conn) {
		return ErrUnavailable
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if !*initialized {
		readCtx, cancel := context.WithTimeout(ctx, wakeRecoveryInterval)
		hub.watermark, err = hub.repo.AgentWakeHighWater(readCtx)
		cancel()
		if err != nil {
			return err
		}
		*initialized = true
	}
	rows, err := hub.read(ctx)
	if err != nil {
		return err
	}
	hub.mu.Lock()
	hub.online = true
	close(hub.ready)
	hub.mu.Unlock()
	slog.Info("agent wake listener ready", "mode", "notify", "listeners", 1, "watermark", hub.watermark, "catchup_rows", rows)
	nextMetrics := time.Now().Add(wakeRecoveryInterval)
	for ctx.Err() == nil {
		waitCtx, cancel := context.WithTimeout(ctx, wakeRecoveryInterval)
		err := conn.Wait(waitCtx)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			pingCtx, stop := context.WithTimeout(ctx, time.Second)
			err = conn.Ping(pingCtx)
			stop()
		}
		if err != nil {
			return err
		}
		rows, err := hub.read(ctx)
		if err != nil {
			return err
		}
		if rows == 0 {
			if time.Now().After(nextMetrics) {
				hub.logMetrics()
				nextMetrics = time.Now().Add(wakeRecoveryInterval)
			}
		}
	}
	return ctx.Err()
}

func (hub *Hub) read(ctx context.Context) (int64, error) {
	var count int64
	for {
		readCtx, cancel := context.WithTimeout(ctx, wakeRecoveryInterval)
		events, err := hub.repo.AgentWakeDeliveries(readCtx, hub.watermark)
		cancel()
		if err != nil {
			return count, err
		}
		hub.publish(events)
		count += int64(len(events))
		hub.mu.Lock()
		hub.rowsRead += int64(len(events))
		hub.mu.Unlock()
		if len(events) < 128 {
			return count, nil
		}
	}
}

func (hub *Hub) publish(events []Delivery) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for _, event := range events {
		for sub := range hub.subscribers {
			if sub.scope != "" && event.UserID != sub.scope && !event.Broadcast {
				continue
			}
			select {
			case sub.events <- event.AgentWakeEvent:
				hub.deliveries++
			default:
				close(sub.events)
				delete(hub.subscribers, sub)
				hub.overflow++
				if hub.overflow == 1 || hub.overflow%100 == 0 {
					slog.Warn("agent wake subscriber backlog", "overflow", hub.overflow, "watermark", hub.watermark)
				}
			}
		}
		hub.watermark = event.Sequence
	}
}

func (hub *Hub) logMetrics() {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	queued := 0
	for sub := range hub.subscribers {
		queued += len(sub.events)
	}
	slog.Info("agent wake listener metrics", "mode", "notify", "listeners", 1, "subscribers", len(hub.subscribers),
		"watermark", hub.watermark, "rows_read_total", hub.rowsRead, "deliveries_total", hub.deliveries,
		"queued_events", queued, "disconnects", hub.disconnects, "overflow", hub.overflow)
}

func (hub *Hub) setOffline() {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if hub.online {
		hub.online = false
		hub.ready = make(chan struct{})
		hub.disconnects++
	}
	for sub := range hub.subscribers {
		close(sub.events)
		delete(hub.subscribers, sub)
	}
}

// Listener is transport-independent: the cmd adapter owns the pgx connection.
type Listener interface {
	Wait(context.Context) error
	Ping(context.Context) error
	Close(context.Context) error
}
type Delivery struct {
	model.AgentWakeEvent
	Broadcast bool
}
type Store interface {
	OpenAgentWakeListener(context.Context) (Listener, error)
	AgentWakeHighWater(context.Context) (int64, error)
	AgentWakeDeliveries(context.Context, int64) ([]Delivery, error)
}

var ErrUnavailable = errors.New("Agent wake runtime unavailable")

// Runtime owns the single listener authority. Start/stop operations are serialized
// separately from subscription reads; a restart never overlaps listener loops.
type Runtime struct {
	lifecycle sync.Mutex
	mu        sync.Mutex
	hub       *Hub
	store     Store
	enabled   bool
}

func New(store Store, enabled bool) *Runtime { return &Runtime{store: store, enabled: enabled} }

// StartAndLog starts the listener for callers whose port has no error channel.
func (r *Runtime) StartAndLog() {
	if err := r.Start(); err != nil {
		slog.Error("agent wake start failed", "error", err)
	}
}

func (r *Runtime) Start() error {
	if r == nil || nilWakePort(r.store) {
		return ErrUnavailable
	}
	r.lifecycle.Lock()
	defer r.lifecycle.Unlock()
	return r.start()
}
func (r *Runtime) start() error {
	if !r.enabled {
		slog.Info("agent wake reader ready", "mode", "poll", "listeners", 0)
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hub != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	hub := &Hub{repo: r.store, subscribers: make(map[*subscriber]struct{}), ready: make(chan struct{}), cancel: cancel, done: make(chan struct{})}
	r.hub = hub
	go hub.run(ctx)
	return nil
}
func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil {
		return ErrUnavailable
	}
	r.lifecycle.Lock()
	defer r.lifecycle.Unlock()
	return r.stop(ctx)
}
func (r *Runtime) stop(ctx context.Context) error {
	r.mu.Lock()
	hub := r.hub
	r.mu.Unlock()
	if hub == nil {
		return nil
	}
	hub.cancel()
	select {
	case <-hub.done:
		r.mu.Lock()
		if r.hub == hub {
			r.hub = nil
		}
		r.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (r *Runtime) Restart(ctx context.Context) error {
	if r == nil || nilWakePort(r.store) {
		return ErrUnavailable
	}
	r.lifecycle.Lock()
	defer r.lifecycle.Unlock()
	if err := r.stop(ctx); err != nil {
		return err
	}
	if err := r.start(); err != nil {
		return err
	}
	hub := r.Current()
	if hub == nil {
		return nil
	}
	hub.mu.Lock()
	ready := hub.ready
	hub.mu.Unlock()
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (r *Runtime) Current() *Hub {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hub
}
func (r *Runtime) Subscribe(scope string) (<-chan model.AgentWakeEvent, int64, <-chan struct{}, func()) {
	hub := r.Current()
	if hub == nil {
		return nil, 0, nil, nil
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if !hub.online {
		return nil, 0, hub.ready, nil
	}
	sub := &subscriber{scope: scope, events: make(chan model.AgentWakeEvent, 512)}
	hub.subscribers[sub] = struct{}{}
	return sub.events, hub.watermark, nil, func() { hub.mu.Lock(); delete(hub.subscribers, sub); hub.mu.Unlock() }
}
