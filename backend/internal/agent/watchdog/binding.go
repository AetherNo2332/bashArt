package watchdog

import (
	"context"
	"errors"
	"reflect"
	"time"
)

var ErrUnavailable = errors.New("Agent watchdog runtime unavailable")

type Binding struct {
	Retired     func(context.Context) (int, error)
	Recoveries  func() (int, error)
	Stalled     func() (int, error)
	Unclaimed   func() (int, error)
	Generations func() (int, error)
	Cleanups    func() (int, error)
}

func (b Binding) SweepRetiredSubagentRuns(ctx context.Context) (int, error) {
	if b.Retired == nil {
		return 0, ErrUnavailable
	}
	return b.Retired(ctx)
}
func (b Binding) SweepWorkerRecoveries() (int, error) {
	if b.Recoveries == nil {
		return 0, ErrUnavailable
	}
	return b.Recoveries()
}
func (b Binding) SweepStalledRuns() (int, error) {
	if b.Stalled == nil {
		return 0, ErrUnavailable
	}
	return b.Stalled()
}
func (b Binding) SweepUnclaimedRuns() (int, error) {
	if b.Unclaimed == nil {
		return 0, ErrUnavailable
	}
	return b.Unclaimed()
}
func (b Binding) SettleGenerations() (int, error) {
	if b.Generations == nil {
		return 0, ErrUnavailable
	}
	return b.Generations()
}
func (b Binding) DrainCleanups() (int, error) {
	if b.Cleanups == nil {
		return 0, ErrUnavailable
	}
	return b.Cleanups()
}

type LoopHost interface {
	GoLoop(func(context.Context)) bool
	IsDraining() bool
}

func Start(host LoopHost, b Binding) error {
	if host == nil {
		return ErrUnavailable
	}
	v := reflect.ValueOf(host)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return ErrUnavailable
	}
	if b.Retired == nil || b.Recoveries == nil || b.Stalled == nil || b.Unclaimed == nil || b.Generations == nil || b.Cleanups == nil {
		return ErrUnavailable
	}
	if !host.GoLoop(func(ctx context.Context) { Loop{Sweeper: b, Interval: time.Minute, Draining: host.IsDraining}.Run(ctx) }) {
		return ErrUnavailable
	}
	return nil
}
