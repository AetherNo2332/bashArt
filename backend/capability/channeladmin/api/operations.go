// axis: channeladmin.api.call-log-operation | root: OperationCreate
package api

// Operation vocabulary for api_call_logs.operation.
//
// This const block is the single source of truth for the closed set of values
// persisted to the call log. Every production write site records its operation
// through one of these constants; a value with no current write site must not
// be added here.
//
// Scope notes (admin-rulings-2026-12-24 §2.9 B1/B5, implicit item 3):
//   - Generation-spec operations (text_to_image / text_to_video /
//     image_to_video / ...) live on the task intent and are NOT persisted to
//     the call log, so they are not part of this vocabulary.
//   - Download / upload events are not persisted this batch (B1) and are
//     deliberately absent.
//   - Legacy lifecycle events (e.g. query-task) enter the vocabulary only
//     after the task/assets write chain is ruled separately (B5); until a real
//     write site exists, they are not listed here.
const (
	// OperationCreate records an upstream task-submission call.
	// Value: "create". Write sites:
	//   - backend/assembly/workbench_worker.go:329 (create transport failure)
	//   - backend/assembly/workbench_worker.go:340 (create response parse failure)
	//   - backend/assembly/workbench_worker.go:349 (create succeeded)
	OperationCreate = "create"

	// OperationPoll records an upstream task-status poll call.
	// Value: "poll". Write site:
	//   - backend/assembly/workbench_worker.go:703
	OperationPoll = "poll"

	// OperationAgent records an agent-protocol model-step upstream call.
	// Value: "agent". Write site:
	//   - backend/assembly/agent_billing.go:390
	OperationAgent = "agent"

	// OperationText records a text-protocol model-step create call.
	// Value: "text". Write site:
	//   - backend/assembly/agent_billing.go:430
	OperationText = "text"
)

// operationValues returns the closed vocabulary in declaration order. The
// slice is built from the constants above on every call (there is no
// package-level mutable list), and each call gets a fresh copy the caller
// must not mutate.
func operationValues() []string {
	return []string{
		OperationCreate,
		OperationPoll,
		OperationAgent,
		OperationText,
	}
}

// isKnownOperation reports whether v is one of the persisted call-log
// operations. The empty string is unknown: the recorder defaults an empty
// status, but an empty operation is not a vocabulary entry.
func isKnownOperation(v string) bool {
	for _, op := range operationValues() {
		if op == v {
			return true
		}
	}
	return false
}
