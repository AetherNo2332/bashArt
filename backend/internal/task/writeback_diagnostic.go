package task

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/task/runtime"
)

// RecordWritebackDiagnostic merges writeback facts without replacing execution
// facts. The caller supplies its error presenter; task owns final sanitization.
func RecordWritebackDiagnostic(value *model.Task, nodeID, outcome, reason string, cause error, safeMessage func(error) string) {
	if value == nil {
		return
	}
	diagnostic := ExecutionDiagnostic(value)
	if diagnostic == nil {
		diagnostic = &model.TaskExecutionDiagnostic{
			Code:              "task_terminal",
			Phase:             "completion",
			TaskSubmitted:     true,
			SubmissionOutcome: SubmissionOutcome(value),
			RetryClass:        "none",
			DiagnosticID:      value.ID,
		}
		if value.Status == model.TaskStatusFailed || value.Status == model.TaskStatusCancelled {
			diagnostic.SafeMessage = SafeMediaTaskError(value)
		}
	}
	diagnostic.WritebackOutcome = outcome
	diagnostic.WritebackReason = strings.TrimSpace(reason)
	diagnostic.WritebackNodeID = strings.TrimSpace(nodeID)
	diagnostic.WritebackMessage = ""
	if cause != nil {
		message := ""
		if safeMessage != nil {
			message = safeMessage(cause)
		}
		diagnostic.WritebackMessage = taskruntime.SafeTaskDiagnosticMessage(message)
	}
	raw, _ := json.Marshal(diagnostic)
	value.ExecutionDiagnosticJSON, value.Diagnostic = string(raw), diagnostic
}
