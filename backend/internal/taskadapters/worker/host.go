// Package worker adapts the process worker primitives, wake channel and
// generation execution scope to the task application's worker host port.
// Every dependency is an explicit function value so this package never holds
// the bootstrap Host or a second worker authority.
package worker

import (
	"context"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// HostOptions is the composition surface of the task worker host.
type HostOptions struct {
	RunLoop             func(func(context.Context)) bool
	RunTask             func(func()) bool
	AcquireSlot         func(context.Context, int) (taskapp.WorkerLease, bool, error)
	Concurrency         func() (int, error)
	Wake                func()
	WakeChannel         func() <-chan struct{}
	WorkerID            func() string
	WithTask            func(context.Context, model.Task) context.Context
	AgentOperation      func(*model.Task) bool
	AgentTimeoutMessage string
	ChannelSlotFailure  func(error) bool
}

type host struct{ options HostOptions }

var _ taskapp.WorkerHost = host{}

// NewHost validates the complete host contract and returns the application
// worker host. A missing member fails closed instead of running a partial loop.
func NewHost(o HostOptions) (taskapp.WorkerHost, error) {
	if o.RunLoop == nil || o.RunTask == nil || o.AcquireSlot == nil || o.Concurrency == nil || o.Wake == nil || o.WakeChannel == nil || o.WorkerID == nil || o.WithTask == nil || o.ChannelSlotFailure == nil {
		return nil, taskapp.ErrUnavailable
	}
	return host{options: o}, nil
}

func (h host) RunLoop(run func(context.Context)) bool { return h.options.RunLoop(run) }
func (h host) RunTask(run func()) bool                { return h.options.RunTask(run) }
func (h host) AcquireSlot(ctx context.Context, limit int) (taskapp.WorkerLease, bool, error) {
	return h.options.AcquireSlot(ctx, limit)
}
func (h host) Concurrency() (int, error)    { return h.options.Concurrency() }
func (h host) Wake()                        { h.options.Wake() }
func (h host) WakeChannel() <-chan struct{} { return h.options.WakeChannel() }
func (h host) WorkerID() string             { return h.options.WorkerID() }
func (h host) AgentOperation(t *model.Task) bool {
	if h.options.AgentOperation == nil {
		return false
	}
	return h.options.AgentOperation(t)
}
func (h host) AgentTimeoutMessage() string       { return h.options.AgentTimeoutMessage }
func (h host) ChannelSlotFailure(err error) bool { return h.options.ChannelSlotFailure(err) }
func (h host) ExecutionContext(ctx context.Context, t model.Task) context.Context {
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	ctx = h.options.WithTask(ctx, t)
	if metadata.SubmissionKey != "" {
		next, _, _ := generation.ExecutionFromContext(ctx)
		next.SubmissionKey = metadata.SubmissionKey
		ctx = generation.WithExecutionMetadata(ctx, next)
	}
	return ctx
}
