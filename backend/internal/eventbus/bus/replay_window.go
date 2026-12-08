package bus

import (
	"context"
	"errors"
	"sort"
	"sync"

	"yingce/backend/internal/eventbus/contract"
)

// ErrReplayGap reports that the requested cursor is older than the retained
// window. Callers must reset instead of pretending a partial replay is complete.
var ErrReplayGap = errors.New("eventbus: replay gap")

// DefaultReplayQueryLimit is the default maximum number of envelopes per replay page.
const DefaultReplayQueryLimit = 256

// ReplayWindow retains the most recent Seq>0 envelopes per scope. It is safe for
// concurrent Append and Replay calls.
type ReplayWindow struct {
	mu       sync.Mutex
	capacity int
	rooms    map[string][]contract.Envelope
}

// NewReplayWindow builds a window with a per-scope capacity. Non-positive
// capacities select the default of 256.
func NewReplayWindow(capacity int) *ReplayWindow {
	if capacity <= 0 {
		capacity = defaultReplayCapacity
	}
	return &ReplayWindow{capacity: capacity, rooms: make(map[string][]contract.Envelope)}
}

// Append records an envelope with a positive sequence. Duplicate sequences keep
// the first copy, which makes race retries deterministic. Once the window is
// full it keeps the highest sequences: a newer sequence replaces the current
// minimum, while a late old sequence is discarded. The return value is the
// number of retained envelopes evicted by this append.
func (w *ReplayWindow) Append(envelope contract.Envelope) int {
	if envelope.Seq <= 0 {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.capacity <= 0 {
		w.capacity = defaultReplayCapacity
	}
	if w.rooms == nil {
		w.rooms = make(map[string][]contract.Envelope)
	}
	roomKey := envelope.Scope.Key()
	events := w.rooms[roomKey]
	minIndex := -1
	for index, existing := range events {
		if existing.Seq == envelope.Seq {
			return 0
		}
		if minIndex == -1 || existing.Seq < events[minIndex].Seq {
			minIndex = index
		}
	}
	if len(events) < w.capacity {
		w.rooms[roomKey] = append(events, envelope)
		return 0
	}
	if minIndex == -1 || envelope.Seq <= events[minIndex].Seq {
		// The window already retains newer sequences; dropping the new event
		// preserves the highest-capacity contract.
		return 0
	}
	events[minIndex] = envelope
	w.rooms[roomKey] = events
	return 1
}

// Replay returns envelopes with Seq greater than after, oldest first. An empty
// after starts at the earliest retained event; a numeric after older than the
// retained window returns ErrReplayGap.
func (w *ReplayWindow) Replay(ctx context.Context, scope contract.Scope, after contract.Cursor, limit int) ([]contract.Envelope, error) {
	rawAfter := string(after)
	hasAfter := rawAfter != ""
	var afterSeq int64
	if hasAfter {
		value, ok := contract.ParseCursorNumber(rawAfter)
		if !ok {
			return nil, contract.ErrInvalidCursor
		}
		afterSeq = value
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if limit <= 0 {
		limit = DefaultReplayQueryLimit
	}

	w.mu.Lock()
	events := append([]contract.Envelope(nil), w.rooms[scope.Key()]...)
	w.mu.Unlock()
	if len(events) == 0 {
		return []contract.Envelope{}, nil
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].Seq < events[j].Seq
	})
	if hasAfter && afterSeq < events[0].Seq-1 {
		return nil, ErrReplayGap
	}

	replayed := make([]contract.Envelope, 0, min(limit, len(events)))
	for _, envelope := range events {
		if hasAfter && envelope.Seq <= afterSeq {
			continue
		}
		if len(replayed) == limit {
			break
		}
		replayed = append(replayed, envelope)
	}
	return replayed, nil
}

// DedupWindow is a bounded FIFO set of publish keys. The empty key is always
// accepted because it cannot be deduplicated.
type DedupWindow struct {
	mu       sync.Mutex
	capacity int
	seen     map[string]struct{}
	order    []string
	head     int
}

// NewDedupWindow builds a deduplication window. Non-positive capacities select
// the default of 1024.
func NewDedupWindow(capacity int) *DedupWindow {
	if capacity <= 0 {
		capacity = defaultDedupCapacity
	}
	return &DedupWindow{
		capacity: capacity,
		seen:     make(map[string]struct{}, capacity),
		order:    make([]string, 0, capacity),
	}
}

// Accept reports whether key is new. A previously accepted key returns false
// until it is evicted by the FIFO window.
func (w *DedupWindow) Accept(key string) bool {
	if key == "" {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.capacity <= 0 {
		w.capacity = defaultDedupCapacity
	}
	if w.seen == nil {
		w.seen = make(map[string]struct{}, w.capacity)
	}
	if _, exists := w.seen[key]; exists {
		return false
	}
	if len(w.order) < w.capacity {
		w.order = append(w.order, key)
		w.seen[key] = struct{}{}
		return true
	}
	delete(w.seen, w.order[w.head])
	w.order[w.head] = key
	w.seen[key] = struct{}{}
	w.head = (w.head + 1) % w.capacity
	return true
}
