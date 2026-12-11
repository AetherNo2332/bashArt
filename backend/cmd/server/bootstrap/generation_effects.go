package bootstrap

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Metadata keeps the runtime method so WithTask stays on the composition root;
// task application owns the persisted task -> execution projection.
func (r *generationRuntime) Metadata(task model.Task) generation.ExecutionMetadata {
	source := taskapp.TaskExecutionMetadataSource{Capability: taskmod.CapabilityFromTaskType}
	if r != nil && r.svc != nil {
		if repo := r.svc.HostRepository(); repo != nil {
			source.BillingMode = func(orderID string) (string, error) {
				order, err := repo.BillingOrder(orderID)
				if err != nil {
					return "", err
				}
				return order.BillingMode, nil
			}
			source.SystemChannel = repo.SystemChannel
		}
	}
	return source.Metadata(task)
}

func defaultVideoPollPolicy() polling.Policy {
	return taskapp.VideoPollPolicy(func(err error) bool {
		code, _ := platform.ChannelSlotFailureDetails(err)
		return code != ""
	})
}
