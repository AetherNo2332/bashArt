package mediaflow

import (
	"context"
	"encoding/json"
)

type CleanupTask struct{ Active, Terminal bool }
type BatchCleanupPort struct {
	Read    func(string) (CleanupTask, error)
	Missing func(error) bool
	Cancel  func(context.Context, string, string) error
	Start   func()
}

// CleanupBatch preserves already submitted upstream media; only work which is
// neither active nor terminal is cancelled. The runner owns eventual writeback.
func CleanupBatch(ctx context.Context, raw json.RawMessage, status string, seen map[string]bool, port BatchCleanupPort) (bool, error) {
	if port.Read == nil || port.Missing == nil || port.Cancel == nil || port.Start == nil || seen == nil {
		return false, ErrUnavailable
	}
	state, err := decodeState(raw)
	if err != nil {
		return false, err
	}
	if state.MediaBatch == nil {
		return false, nil
	}
	for _, item := range state.MediaBatch.Items {
		id := item.taskID()
		if item.Status != cloudAgentMediaBatchItemSubmitted || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		task, err := port.Read(id)
		if port.Missing(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if task.Active || task.Terminal {
			continue
		}
		if err := cancelCleanupTask(ctx, status, id, port); err != nil {
			return false, err
		}
	}
	if state.MediaBatch.inFlight() > 0 || state.MediaBatch.active() {
		port.Start()
		return true, nil
	}
	return false, nil
}
func cancelCleanupTask(ctx context.Context, status, id string, port BatchCleanupPort) error {
	source := "parent_failed"
	if status == "cancelled" {
		source = "parent_cancelled"
	}
	if err := port.Cancel(ctx, id, source); err != nil {
		latest, readErr := port.Read(id)
		if readErr != nil || !latest.Terminal {
			return err
		}
	}
	return nil
}
