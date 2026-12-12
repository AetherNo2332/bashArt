package application

import (
	tasks "yingce/backend/internal/task/canvasbinding"
)

// TaskOptions layers the canvas output hook over the transaction-bound task
// hooks the composition root already assembled. Repository-bound closures stay
// with the adapters so this package has no persistence dependency.
func TaskOptions(base tasks.ServiceOptions, output *OutputProcessor) (tasks.ServiceOptions, error) {
	if missing(output) {
		return tasks.ServiceOptions{}, ErrUnavailable
	}
	base.PrepareOutput = output.PrepareCanvasTaskOutput
	return base, nil
}
