package drama

import "context"

// WorkerLifecycle is the process lifecycle surface drama scheduling needs. The
// concrete platform worker satisfies it; the domain only sees these three calls.
type WorkerLifecycle interface {
	GoLoop(func(context.Context)) bool
	GoTask(func()) bool
	IsDraining() bool
}

// WorkerOptions binds the scheduler wake channel to the process lifecycle and
// the task dispatcher wake callback.
type WorkerOptions struct {
	Lifecycle WorkerLifecycle
	Dispatch  func()
}

// WorkerAdapter implements WorkerPort over the narrow lifecycle above. The wake
// channel belongs to this adapter so each runtime keeps its own scheduler signal.
type WorkerAdapter struct {
	lifecycle WorkerLifecycle
	wake      chan struct{}
	dispatch  func()
}

var _ WorkerPort = (*WorkerAdapter)(nil)

func NewWorkerAdapter(options WorkerOptions) *WorkerAdapter {
	return &WorkerAdapter{lifecycle: options.Lifecycle, wake: make(chan struct{}, 1), dispatch: options.Dispatch}
}

// Available reports whether the adapter holds a live lifecycle, wake channel and
// dispatcher; composition rejects partially built values through it.
func (w *WorkerAdapter) Available() bool {
	return w != nil && !nilPort(w.lifecycle) && w.wake != nil && w.dispatch != nil
}

func (w *WorkerAdapter) RunLoop(fn func(context.Context)) bool {
	if !w.Available() {
		return false
	}
	return w.lifecycle.GoLoop(fn)
}

func (w *WorkerAdapter) RunTask(fn func()) bool {
	if !w.Available() {
		return false
	}
	return w.lifecycle.GoTask(fn)
}

func (w *WorkerAdapter) IsDraining() bool {
	if !w.Available() {
		return true
	}
	return w.lifecycle.IsDraining()
}

func (w *WorkerAdapter) WakeScheduler() {
	if !w.Available() {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *WorkerAdapter) SchedulerWake() <-chan struct{} {
	if !w.Available() {
		return nil
	}
	return w.wake
}

func (w *WorkerAdapter) WakeDispatcher() {
	if !w.Available() {
		return
	}
	w.dispatch()
}
