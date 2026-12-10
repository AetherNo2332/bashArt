package application

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ProjectLogPorts struct {
	Task   func(string) (*model.Task, error)
	Append func(*model.TaskLog) error
}

// AppendProjectLog enriches task logs when task metadata is available. Metadata
// reads remain best effort; persistence failures retain their original cause.
func AppendProjectLog(ports ProjectLogPorts, userID, taskID, level, message, detail string) error {
	if ports.Task == nil || ports.Append == nil {
		return ErrUnavailable
	}
	traceID, requestID := "", ""
	if taskID != "" {
		if value, err := ports.Task(taskID); err == nil && value != nil {
			traceID, requestID = value.TraceID, value.RequestID
		}
	}
	return ports.Append(&model.TaskLog{
		ID: kernel.NewID(), UserID: userID, TaskID: taskID,
		TraceID: traceID, RequestID: requestID, Level: level, Message: message,
		Payload: TruncateLogPayload(detail, 4000),
	})
}
