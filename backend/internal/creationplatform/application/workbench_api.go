package application

import (
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/workbench"
)

// WorkbenchTaskRequest projects resolved workbench intent without submitting it.
// The private policy retains route, slot metadata and workbench admission fields.
func (s *GenerationRuntime) WorkbenchTaskRequest(userID, projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution, traceID, requestID string) (TaskRequest, error) {
	if err := s.ready(); err != nil {
		return TaskRequest{}, err
	}
	return workbenchTaskRequest(s, userID, projectID, req, resolved, traceID, requestID)
}

// WorkbenchPlatformRequest shares the same parameter and model-selection policy
// used by workbench submission, without requiring a generation runtime.
func WorkbenchPlatformRequest(projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution) (cp.GenerationRequest, error) {
	return workbenchPlatformRequest(projectID, req, resolved)
}
