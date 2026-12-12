package storage

import "sync"

// ReservationState owns the process-wide storage capacity lock and the pending
// upload bytes shared by task admission and resource writers. Keeping the map
// private prevents a second, unsynchronised copy in the composition root.
type ReservationState struct {
	mu      sync.Mutex
	pending map[string]int64
}

func NewReservationState() *ReservationState {
	return &ReservationState{pending: make(map[string]int64)}
}

func (s *ReservationState) Lock() { s.mu.Lock() }

func (s *ReservationState) Unlock() { s.mu.Unlock() }

func (s *ReservationState) PendingStorageBytes(userID string) int64 {
	if s == nil {
		return 0
	}
	return s.pending[userID]
}

func (s *ReservationState) AddPendingStorageBytes(userID string, size int64) {
	if s == nil {
		return
	}
	if s.pending == nil {
		s.pending = make(map[string]int64)
	}
	s.pending[userID] += size
}

func (s *ReservationState) DecreasePendingStorageBytes(userID string, size int64) {
	if s == nil {
		return
	}
	remaining := s.pending[userID] - size
	if remaining > 0 {
		s.pending[userID] = remaining
		return
	}
	delete(s.pending, userID)
}
