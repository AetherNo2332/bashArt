package mediaflow

import (
	"errors"
	"yingce/backend/internal/kernel"
)

type TerminalCleanupPort struct {
	Write     func() error
	Missing   func(error) bool
	SafeError func(error) string
}

func CleanupNeedsMedia(taskID, canvasID string) bool { return taskID != "" && canvasID != "" }

// CompleteTerminalCleanup tolerates only a disappeared target or a recoverable
// user/content conflict. Infrastructure errors abort the host transaction.
func CompleteTerminalCleanup(hasTask bool, port TerminalCleanupPort) (string, error) {
	if port.Write == nil || port.Missing == nil || port.SafeError == nil {
		return "", ErrUnavailable
	}
	if !hasTask {
		return "", nil
	}
	err := port.Write()
	if err == nil {
		return "", nil
	}
	if !terminalCleanupTolerates(err, port.Missing) {
		return "", err
	}
	return port.SafeError(err) + "；任务记录保留在任务中心", nil
}

func terminalCleanupTolerates(err error, missing func(error) bool) bool {
	if missing(err) {
		return true
	}
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && (appErr.Status == 400 || appErr.Status == 409)
}
