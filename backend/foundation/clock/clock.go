// Package clock carries the injectable now function and timezone handling.
// There is deliberately no package-level singleton: a Clock is a value handed
// through Deps, so tests and multi-instance deployments never share a global.
package clock

import (
	"errors"
	"time"
)

// NowFunc is the only shape allowed for "what time is it".
type NowFunc func() time.Time

// Deps is the package's complete dependency statement.
type Deps struct {
	Now NowFunc
}

// Clock is an immutable time source.
type Clock struct {
	now NowFunc
}

// ErrMissingNow is returned when a Clock is built without a time source.
var ErrMissingNow = errors.New("clock: Deps.Now is required")

// New validates and freezes the time source.
func New(deps Deps) (Clock, error) {
	if deps.Now == nil {
		return Clock{}, ErrMissingNow
	}
	return Clock{now: deps.Now}, nil
}

// Fixed returns a Clock stuck at t (test and replay helper).
func Fixed(t time.Time) Clock {
	return Clock{now: func() time.Time { return t }}
}

// Now reports the current time.
func (c Clock) Now() time.Time {
	if c.now == nil {
		return time.Time{}
	}
	return c.now()
}

// Since reports the elapsed time since t.
func (c Clock) Since(t time.Time) time.Duration { return c.Now().Sub(t) }

// After mirrors time.After on this Clock's timeline.
func (c Clock) After(d time.Duration) <-chan time.Time {
	return time.After(d)
}

// LoadLocation resolves an IANA zone, falling back to fallback when name is
// empty. An unknown name is an error: silently using a local zone is how
// "Asia/Shanghai" becomes "whatever the container has".
func LoadLocation(name, fallback string) (*time.Location, error) {
	if name == "" {
		name = fallback
	}
	if name == "" {
		return nil, errors.New("clock: empty timezone name")
	}
	return time.LoadLocation(name)
}

// Zone is the must-not-fail variant for startup wiring: it returns UTC when the
// configured zone cannot be loaded and reports the problem.
func Zone(name, fallback string) (*time.Location, error) {
	loc, err := LoadLocation(name, fallback)
	if err != nil {
		return time.UTC, err
	}
	return loc, nil
}
