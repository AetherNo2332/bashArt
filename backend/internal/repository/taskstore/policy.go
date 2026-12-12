package taskstore

import (
	"yingce/backend/internal/platform"
	taskapp "yingce/backend/internal/task/application"
)

// PolicyFromRuntime projects the platform runtime policy onto the task
// application's consumer policy. The task package owns its projection so a
// platform type never crosses the capability boundary.
func PolicyFromRuntime(p platform.RuntimePolicySetting) taskapp.Policy {
	taskPolicy, resourcePolicy := p.Task, p.Resource
	return taskapp.Policy{ActiveTaskLimit: taskPolicy.ActiveTaskLimit, Resource: taskapp.ResourcePolicy{StoredFileGB: resourcePolicy.StoredFileGB, DailyUploadMB: resourcePolicy.DailyUploadMB, GeneratedFileMB: resourcePolicy.GeneratedFileMB, StructuredDataMB: resourcePolicy.StructuredDataMB, TaskDataGB: resourcePolicy.TaskDataGB, AssetCount: resourcePolicy.AssetCount, CanvasCount: resourcePolicy.CanvasCount, TaskCount: resourcePolicy.TaskCount}, Timeouts: taskapp.Timeouts{AgentStepTimeoutSeconds: taskPolicy.AgentStepTimeoutSeconds, DefaultTimeoutMinutes: taskPolicy.DefaultTimeoutMinutes, VideoTimeoutMinutes: taskPolicy.VideoTimeoutMinutes, ImageTimeoutMinutes: taskPolicy.ImageTimeoutMinutes, AudioTimeoutMinutes: taskPolicy.AudioTimeoutMinutes, TextTimeoutMinutes: taskPolicy.TextTimeoutMinutes}}
}
