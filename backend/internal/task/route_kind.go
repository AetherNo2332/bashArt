package task

// Route kinds are explicit public task-submission intent.
const (
	TaskRouteLogicalModel  = "logical_model"
	TaskRouteSystemChannel = "system_channel"
	TaskRouteCustomChannel = "custom_channel"
	TaskRouteWorkflow      = "workflow"
)
