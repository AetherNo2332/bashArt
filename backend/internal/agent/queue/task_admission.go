package queue

import "yingce/backend/internal/model"

// TaskLookupPort reads a task within its owner's scope. Admission replay never
// substitutes an unscoped read or creates a task through this port.
type TaskLookupPort interface {
	TaskForUser(userID, taskID string) (*model.Task, error)
}

type TaskAdmission struct {
	ID         string
	AgentRunID string
}

// TaskForAdmission replays only the deterministic task registered for this
// owner and run. Lookup failures remain misses so the caller retains the
// original creation error rather than bypassing admission.
func TaskForAdmission(lookup TaskLookupPort, userID string, admission TaskAdmission) *model.Task {
	if lookup == nil || userID == "" || admission.ID == "" || admission.AgentRunID == "" {
		return nil
	}
	task, err := lookup.TaskForUser(userID, admission.ID)
	if err != nil || task == nil || task.UserID != userID || task.ID != admission.ID {
		return nil
	}
	if !TaskAdmissionIsCurrent(admission.ID, admission.AgentRunID, task.AgentRunID) {
		return nil
	}
	return task
}
