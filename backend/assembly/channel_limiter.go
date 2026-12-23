package assembly

import (
	"context"
	"sync"
)

// ChannelLimiter bounds concurrent upstream executions per channel ID without
// polling or background goroutines. Dynamic limits are evaluated per Acquire
// call against the channel's live active count, so raising or lowering a
// channel's limit takes effect immediately for subsequent calls and releases.
type ChannelLimiter struct {
	mu       sync.Mutex
	channels map[string]*channelState
}

type channelState struct {
	active  int
	waiters []*channelWaiter
}

type channelWaiter struct {
	limit int
	ready chan struct{}
}

// NewChannelLimiter constructs a ready-to-use per-channel concurrency limiter.
func NewChannelLimiter() *ChannelLimiter {
	return &ChannelLimiter{
		channels: make(map[string]*channelState),
	}
}

func noopChannelRelease() {}

// Acquire blocks until fewer than limit executions are active for channelID or
// ctx is done. An empty channelID, a non-positive limit, or a nil receiver
// imposes no limit and returns an idempotent no-op release function.
func (l *ChannelLimiter) Acquire(ctx context.Context, channelID string, limit int) (release func(), err error) {
	if l == nil || channelID == "" || limit <= 0 {
		return noopChannelRelease, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	l.mu.Lock()
	if l.channels == nil {
		l.channels = make(map[string]*channelState)
	}
	state := l.channels[channelID]
	if state == nil {
		state = &channelState{}
		l.channels[channelID] = state
	}
	if state.active < limit {
		state.active++
		l.mu.Unlock()
		return l.makeRelease(channelID), nil
	}
	waiter := &channelWaiter{
		limit: limit,
		ready: make(chan struct{}),
	}
	state.waiters = append(state.waiters, waiter)
	l.mu.Unlock()

	select {
	case <-waiter.ready:
		return l.makeRelease(channelID), nil
	case <-ctx.Done():
		l.mu.Lock()
		if removeChannelWaiter(state, waiter) {
			if state.active == 0 && len(state.waiters) == 0 {
				delete(l.channels, channelID)
			}
			l.mu.Unlock()
			return nil, ctx.Err()
		}
		// releaseLocked already removed waiter and handed it a slot; return
		// that slot immediately so a canceled Acquire never leaks capacity.
		l.releaseLocked(channelID, state)
		l.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (l *ChannelLimiter) makeRelease(channelID string) func() {
	var released bool
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if released {
			return
		}
		released = true
		state := l.channels[channelID]
		if state == nil {
			return
		}
		l.releaseLocked(channelID, state)
	}
}

// releaseLocked requires l.mu to be held. It decrements the active count and
// hands capacity directly to eligible waiters in FIFO order.
func (l *ChannelLimiter) releaseLocked(channelID string, state *channelState) {
	if state.active > 0 {
		state.active--
	}
	kept := state.waiters[:0]
	for _, w := range state.waiters {
		if state.active < w.limit {
			state.active++
			close(w.ready)
			continue
		}
		kept = append(kept, w)
	}
	for i := len(kept); i < len(state.waiters); i++ {
		state.waiters[i] = nil
	}
	state.waiters = kept
	if state.active == 0 && len(state.waiters) == 0 {
		delete(l.channels, channelID)
	}
}

func removeChannelWaiter(state *channelState, target *channelWaiter) bool {
	for i, w := range state.waiters {
		if w == target {
			copy(state.waiters[i:], state.waiters[i+1:])
			state.waiters[len(state.waiters)-1] = nil
			state.waiters = state.waiters[:len(state.waiters)-1]
			return true
		}
	}
	return false
}
