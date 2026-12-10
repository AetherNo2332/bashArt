package geminicache

import (
	"context"
	"strings"
	"sync"
)

func (s *Runtime) acquire(ctx context.Context, key string) (func(), bool) {
	if s == nil || strings.TrimSpace(key) == "" {
		return nil, false
	}
	s.mu.Lock()
	lock := s.locks[key]
	if lock == nil {
		lock = &keyLock{token: make(chan struct{}, 1)}
		lock.token <- struct{}{}
		s.locks[key] = lock
	}
	lock.refs++
	s.mu.Unlock()
	select {
	case <-lock.token:
		localRelease := func() { lock.token <- struct{}{}; s.releaseRef(key, lock) }
		var distributedRelease func()
		if s.coordinator != nil {
			release, err := s.coordinator.AcquireWithWait(ctx, "gemini-agent-cache:"+key, 1, leaseTTL)
			if err != nil || release == nil {
				localRelease()
				return nil, false
			}
			distributedRelease = release
		}
		var once sync.Once
		return func() {
			once.Do(func() {
				if distributedRelease != nil {
					distributedRelease()
				}
				localRelease()
			})
		}, true
	case <-ctx.Done():
		s.releaseRef(key, lock)
		return nil, false
	}
}
func (s *Runtime) releaseRef(key string, lock *keyLock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock.refs--
	if lock.refs <= 0 && s.locks[key] == lock {
		delete(s.locks, key)
	}
}
