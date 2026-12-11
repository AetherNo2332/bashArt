package drama

import (
	"context"
	"sync"
	"time"
)

// Drama tail frames are extracted outside the scheduler loop: downloading a
// segment video (up to 3 minutes), grabbing the last frame with ffmpeg and
// uploading it would otherwise stop every production from dispatching for that
// long. Background extraction dedupes by video resource, runs at most
// tailConcurrency at once in one process, and uses a lease across instances so
// the same segment is not extracted twice; the result is written and the
// scheduler woken.
const (
	tailConcurrency = 4
	// tailLeaseTTL covers one extraction: 3 minutes of download, 1 minute of
	// ffmpeg, upload and row write.
	tailLeaseTTL = 8 * time.Minute
	// tailFailureLimit bounds the in-process failure cache; normally the next
	// scheduler round takes it.
	tailFailureLimit = 256
)

// TailWorkerOptions binds the background tail extraction to the worker
// lifecycle and the cross-instance coordinator.
type TailWorkerOptions struct {
	Coordinator   CoordinatorPort
	RunTask       func(func()) bool
	Draining      func() bool
	WakeScheduler func()
}

// TailWorker dedupes, leases and remembers failures for tail extraction.
type TailWorker struct {
	options TailWorkerOptions
	mu      sync.Mutex
	running map[string]bool
	failed  map[string]error
}

func NewTailWorker(options TailWorkerOptions) (*TailWorker, error) {
	for _, value := range []any{options.Coordinator, options.RunTask, options.Draining, options.WakeScheduler} {
		if jobPortMissing(value) {
			return nil, ErrTaskControlUnavailable
		}
	}
	return &TailWorker{options: options, running: map[string]bool{}, failed: map[string]error{}}, nil
}

var _ TailPort = (*TailWorker)(nil)

// StartTail runs work in the background. It returns false without starting when
// the same resource is already running, this process is at capacity, or the
// service is draining; the caller retries on the next round. The work error is
// kept until TakeTailFailure reads it.
func (w *TailWorker) StartTail(resourceID string, work func() error) bool {
	if w == nil || work == nil || w.options.Draining == nil || w.options.RunTask == nil || w.options.WakeScheduler == nil {
		return false
	}
	if w.options.Draining() {
		return false
	}
	w.mu.Lock()
	if w.running == nil {
		w.running, w.failed = map[string]bool{}, map[string]error{}
	}
	if w.running[resourceID] || len(w.running) >= tailConcurrency {
		w.mu.Unlock()
		return false
	}
	w.running[resourceID] = true
	w.mu.Unlock()
	started := w.options.RunTask(func() {
		var workErr error
		done := false
		if release, acquired := w.acquire(resourceID); acquired {
			workErr, done = work(), true
			release()
		}
		w.mu.Lock()
		delete(w.running, resourceID)
		if workErr != nil {
			if len(w.failed) >= tailFailureLimit {
				w.failed = map[string]error{}
			}
			w.failed[resourceID] = workErr
		}
		w.mu.Unlock()
		// Do not wake while another instance extracts the same segment; the
		// normal poll picks it up instead of spinning on the lease.
		if done {
			w.options.WakeScheduler()
		}
	})
	if !started {
		w.mu.Lock()
		delete(w.running, resourceID)
		w.mu.Unlock()
	}
	return started
}

func (w *TailWorker) acquire(resourceID string) (func(), bool) {
	if w == nil || jobPortMissing(w.options.Coordinator) {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	release, acquired, err := w.options.Coordinator.Acquire(ctx, "drama-tail:"+resourceID, 1, tailLeaseTTL)
	if err != nil || !acquired || release == nil {
		return nil, false
	}
	return release, true
}

// TakeTailFailure returns and clears the latest background extraction failure
// for the video resource; nil when there is none.
func (w *TailWorker) TakeTailFailure(resourceID string) error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.failed[resourceID]
	delete(w.failed, resourceID)
	return err
}

// RunningCount reports the in-process in-flight tail extractions.
func (w *TailWorker) RunningCount() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.running)
}
