// Recovery separates polling cadence from bounded claiming and task launch.
package scheduler

import (
	"context"
	"log"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Operations) Wake() {
	if s == nil || s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *Operations) Start() error {
	if err := s.Ready(); err != nil {
		return err
	}
	if !s.runtime.GoLoop(s.loop) {
		return ErrUnavailable
	}
	return nil
}
func (s *Operations) loop(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	slots := make(chan struct{}, 16)
	for {
		if ctx.Err() != nil {
			return
		}
		if !s.runtime.IsDraining() {
			s.recoverOperations(slots)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.wake:
		}
	}
}

func (s *Operations) recoverOperations(slots chan struct{}) {
	operations, err := s.store.AgentToolOperations(64)
	if err != nil {
		log.Printf("agent tool recovery: %v", err)
	}
	for _, op := range operations {
		if len(slots) >= cap(slots) {
			return
		}
		s.claimOperation(op, slots)
	}
}

func (s *Operations) claimOperation(op model.AgentToolOperation, slots chan struct{}) {
	run, err := s.store.CloudAgent(op.UserID, op.RunID)
	if err != nil || run.Status == "waiting_approval" {
		return
	}
	owner := s.workerID + ":" + kernel.NewID()
	claimed, err := s.store.ClaimAgentToolOperation(op.ID, owner)
	if err != nil || !claimed {
		return
	}
	slots <- struct{}{}
	if !s.runtime.GoTask(func() {
		defer func() {
			<-slots
		}()
		s.Run(&op, owner)
	}) {
		<-slots
	}
}
