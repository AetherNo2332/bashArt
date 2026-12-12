package platform

import (
	"context"
	"sync"
)

// Process owns the process-wide worker runtime and the ordered starter list.
// The composition root keeps construction wiring; this type owns start, drain
// and stop state so it is not duplicated on a service aggregate.
type Process struct {
	mu       sync.Mutex
	workers  *Worker
	starters []func()
	wake     chan struct{}
	id       string
	err      error
	prepared bool
}

func (p *Process) Prepared() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.prepared
}

func (p *Process) MarkPrepared() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prepared = true
}

func (p *Process) SetIdentity(id string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.id = id
}

func (p *Process) Identity() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.id
}

func (p *Process) SetError(err error) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *Process) Error() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func NewProcess() *Process {
	return &Process{workers: &Worker{}, wake: make(chan struct{}, 1)}
}

// Worker returns the single worker runtime, creating it for test literals.
func (p *Process) Worker() *Worker {
	if p == nil {
		return &Worker{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.workers == nil {
		p.workers = &Worker{}
	}
	return p.workers
}

func (p *Process) AddStarters(starters ...func()) {
	if p == nil || len(starters) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.starters = append(p.starters, starters...)
}

func (p *Process) SetStarters(starters ...func()) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.starters = append([]func(){}, starters...)
}

// Start starts the worker runtime once and then runs each domain starter in
// registration order. It reports whether this call started the runtime.
func (p *Process) Start() (context.Context, bool) {
	if p == nil {
		return nil, false
	}
	ctx, started := p.Worker().Start()
	if !started {
		return ctx, false
	}
	p.mu.Lock()
	starters := append([]func(){}, p.starters...)
	p.mu.Unlock()
	for _, start := range starters {
		if start != nil {
			start()
		}
	}
	return ctx, true
}

func (p *Process) BeginDrain() {
	if p == nil {
		return
	}
	p.Worker().BeginDrain()
}

func (p *Process) Stop(ctx context.Context) error {
	if p == nil {
		return nil
	}
	return p.Worker().Stop(ctx)
}

func (p *Process) IsDraining() bool {
	if p == nil {
		return false
	}
	return p.Worker().IsDraining()
}

func (p *Process) ActiveTaskCount() int64 {
	if p == nil {
		return 0
	}
	return p.Worker().ActiveTaskCount()
}

func (p *Process) GoLoop(fn func(context.Context)) bool {
	if p == nil {
		return false
	}
	return p.Worker().GoLoop(fn)
}

// Wake nudges the task dispatcher without blocking. The channel is owned by the
// process runtime so the composition root does not carry a second wake state.
func (p *Process) Wake() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.wake == nil {
		p.wake = make(chan struct{}, 1)
	}
	wake := p.wake
	p.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (p *Process) WakeChannel() <-chan struct{} {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.wake == nil {
		p.wake = make(chan struct{}, 1)
	}
	return p.wake
}
