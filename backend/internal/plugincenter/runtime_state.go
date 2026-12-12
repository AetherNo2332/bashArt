package plugincenter

import "sync"

// RuntimeState owns the configured plugin runtime and its construction error.
// The composition root configures it once; readers resolve the same instance.
type RuntimeState struct {
	mu      sync.RWMutex
	runtime *Runtime
	err     error
}

func NewRuntimeState() *RuntimeState { return &RuntimeState{} }

func (s *RuntimeState) Set(runtime *Runtime, err error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runtime, s.err = runtime, err
}

func (s *RuntimeState) Runtime() *Runtime {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runtime
}

func (s *RuntimeState) Err() error {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.err
}
