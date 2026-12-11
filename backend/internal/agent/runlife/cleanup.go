package runlife

import (
	"context"
	"yingce/backend/internal/model"
)

type CleanupTask struct {
	ID                    string
	Cancellable, Terminal bool
}
type CleanupTasks struct {
	Read    func(string) (CleanupTask, error)
	Missing func(error) bool
	Cancel  func(context.Context, string, string) error
}

// CleanupTaskIntent maps the cleanup source to the existing task cancellation
// intent so both HTTP cancellation and the watchdog share one projection.
func CleanupTaskIntent(source string) model.TaskCancellationIntent {
	if source == "parent_cancelled" {
		return model.TaskCancellationParentCancelled
	}
	return model.TaskCancellationParentFailed
}

func CancelCleanupTasks(ctx context.Context, status string, ids []string, port CleanupTasks) (map[string]bool, error) {
	if port.Read == nil || port.Missing == nil || port.Cancel == nil {
		return nil, ErrUnavailable
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		task, err := port.Read(id)
		if port.Missing(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !task.Cancellable {
			continue
		}
		source := "parent_failed"
		if status == "cancelled" {
			source = "parent_cancelled"
		}
		if err = port.Cancel(ctx, id, source); err != nil {
			latest, readErr := port.Read(id)
			if readErr != nil || !latest.Terminal {
				return nil, err
			}
		}
	}
	return seen, nil
}

type Drain[T any] struct {
	Pending  func(int) ([]T, error)
	Finish   func(context.Context, T) error
	Conflict func(error) bool
	Log      func(T, error)
}

func DrainCleanups[T any](port Drain[T]) (int, error) {
	if port.Pending == nil || port.Finish == nil || port.Conflict == nil || port.Log == nil {
		return 0, ErrUnavailable
	}
	runs, err := port.Pending(20)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, run := range runs {
		if err := port.Finish(context.Background(), run); err != nil {
			if !port.Conflict(err) {
				port.Log(run, err)
			}
			continue
		}
		done++
	}
	return done, nil
}
