package taskadapters

import (
	"context"
	"errors"
	"fmt"
	"strings"

	taskapi "bashart/backend/capability/task/api"
)

// ResultSink delivers a completed task to one consumer's callback. It is the
// only result-writeback seam; the task capability remains the durable owner.
type ResultSink interface {
	Deliver(ctx context.Context, taskID string, completion taskapi.Completion) error
}

// SinkDeps registers consumers by their durable consumer kind.
type SinkDeps struct {
	Sinks map[string]ResultSink
}

// SinkRouter routes terminal results by consumer kind without interpreting
// workbench, task-center or worker business rules.
type SinkRouter struct {
	sinks map[string]ResultSink
}

// NewSinkRouter validates and copies the consumer sink table.
func NewSinkRouter(deps SinkDeps) (*SinkRouter, error) {
	if len(deps.Sinks) == 0 {
		return nil, errors.New("taskadapters: at least one result sink is required")
	}
	out := make(map[string]ResultSink, len(deps.Sinks))
	for consumer, sink := range deps.Sinks {
		consumer = strings.TrimSpace(consumer)
		if consumer == "" || sink == nil {
			return nil, errors.New("taskadapters: consumer kind and sink must be non-empty")
		}
		out[consumer] = sink
	}
	return &SinkRouter{sinks: out}, nil
}

// Deliver routes one terminal completion. A missing consumer is fail-closed.
func (r *SinkRouter) Deliver(ctx context.Context, consumer, taskID string, completion taskapi.Completion) error {
	if r == nil {
		return errors.New("taskadapters: sink router is nil")
	}
	sink, ok := r.sinks[strings.TrimSpace(consumer)]
	if !ok || sink == nil {
		return fmt.Errorf("taskadapters: no result sink for consumer %q", consumer)
	}
	return sink.Deliver(ctx, taskID, completion)
}
