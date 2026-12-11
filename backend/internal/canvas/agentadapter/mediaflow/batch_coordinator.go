package mediaflow

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// BatchCoordinator owns media runner lifetimes for cloud Agent runs. A runner
// is keyed by run, cancelled on shutdown, and allowed to finish its terminal
// failure write before Close returns.
type BatchCoordinator struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	waiters map[string]context.CancelFunc
	closed  bool

	load      func(userID, runID string) (*model.CloudAgentExecution, error)
	terminate func(*model.CloudAgentExecution, string) error
}

type BatchCoordinatorDeps struct {
	Load      func(userID, runID string) (*model.CloudAgentExecution, error)
	Terminate func(*model.CloudAgentExecution, string) error
}

func NewBatchCoordinator(deps BatchCoordinatorDeps) *BatchCoordinator {
	return &BatchCoordinator{load: deps.Load, terminate: deps.Terminate}
}

// Start launches execute unless the same run already has a live runner or the
// coordinator has closed. A control verb may commit during shutdown; refusing
// the runner there must not turn a successful checkpoint into a failed request.
func (b *BatchCoordinator) Start(userID, runID string, execute func(context.Context) error) error {
	if b == nil || runID == "" || execute == nil {
		return ErrUnavailable
	}
	key := "batch:" + runID
	ctx, cancel := context.WithCancel(context.Background())
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		cancel()
		return nil
	}
	if b.waiters == nil {
		b.waiters = make(map[string]context.CancelFunc)
	}
	if _, exists := b.waiters[key]; exists {
		b.mu.Unlock()
		cancel()
		return nil
	}
	b.waiters[key] = cancel
	b.wg.Add(1)
	b.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			b.mu.Lock()
			delete(b.waiters, key)
			b.mu.Unlock()
			b.wg.Done()
		}()
		if err := execute(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("Agent media runner failed", "run", runID, "error", err)
			if b.load == nil || b.terminate == nil {
				return
			}
			if run, readErr := b.load(userID, runID); readErr == nil {
				message, _ := agentruntime.UserFailureMessage(runID, err)
				_ = b.terminate(run, message)
			}
		}
	}()
	return nil
}

// Close stops accepting runners, cancels live ones, and waits for their
// deferred cleanup. It is safe to call more than once.
func (b *BatchCoordinator) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	for _, cancel := range b.waiters {
		cancel()
	}
	b.mu.Unlock()
	b.wg.Wait()
}
