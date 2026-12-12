package canvasbinding

import (
	"context"
	"errors"

	"yingce/backend/internal/task"
)

// ErrMaterializerUnwired means the composition root has not injected the canvas
// materializer. Materialization fails closed instead of reporting a write that
// never happened.
var ErrMaterializerUnwired = errors.New("canvas task materializer is not wired")

// Materialize writes a terminal task result back into its canvas binding. The
// canvas domain owns the write; this facade keeps the task-facing lifecycle
// entry point its current callers use.
func (s *Service) Materialize(ctx context.Context, taskID string) error {
	engine, err := s.materializerPort()
	if err != nil {
		return err
	}
	return engine.Materialize(ctx, taskID)
}

// DrainMaterializations retries the pending materialization queue.
func (s *Service) DrainMaterializations(ctx context.Context) error {
	engine, err := s.materializerPort()
	if err != nil {
		return err
	}
	return engine.DrainMaterializations(ctx)
}

// MaterializeLeased is the sink-facing entry point. Authority comes only from
// the execution lease; the canvas materializer revalidates it against the
// control and canvas bindings before any canvas write starts.
func (s *Service) MaterializeLeased(ctx context.Context, lease task.ExecutionLease) error {
	engine, err := s.materializerPort()
	if err != nil {
		return err
	}
	return engine.MaterializeLeased(ctx, lease)
}

func (s *Service) materializerPort() (MaterializerPort, error) {
	if s == nil || s.engine == nil {
		return nil, ErrMaterializerUnwired
	}
	return s.engine, nil
}
