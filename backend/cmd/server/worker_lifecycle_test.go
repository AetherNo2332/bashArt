package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/assembly"
)

// TestStartWorkers_HandleDrainsBeforeWait proves the assembly-root worker
// handle closes once its worker loops return. The invariant is the shutdown
// order (HTTP drain → maintenance stop → bounded worker wait → deferred
// DB/Redis closes), exercised through the public handle API.
func TestStartWorkers_HandleDrainsBeforeWait(t *testing.T) {
	handle := (&assembly.Platform{}).StartWorkers(context.Background(), time.Millisecond)
	waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := handle.Wait(waitCtx); err != nil {
		t.Fatalf("Wait after workers drained: %v", err)
	}
}

// TestWorkerHandle_WaitIsBounded proves a worker group that never drains
// cannot hold the process open past the shutdown timeout: the zero-value
// handle never closes, so Wait must surface the bounded context expiry.
func TestWorkerHandle_WaitIsBounded(t *testing.T) {
	handle := &assembly.WorkerHandle{}
	waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	err := handle.Wait(waitCtx)
	if err == nil {
		t.Fatal("Wait on a never-draining handle returned nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait error = %v, want context.DeadlineExceeded", err)
	}
}

func TestWorkerHandle_WaitOnNilHandle(t *testing.T) {
	var handle *assembly.WorkerHandle
	if err := handle.Wait(context.Background()); err != nil {
		t.Fatalf("Wait on nil handle: %v", err)
	}
}