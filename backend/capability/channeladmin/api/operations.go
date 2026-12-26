// axis: channeladmin.api.call-log-operation | root: OperationCreate
package api

// CallLogOperation is the closed vocabulary persisted on
// api_call_logs.operation. The declaration below is the single source of
// truth for both the Go validation and the generated TypeScript union; every
// production write site records its operation through one of these constants.
// tsdeclgen:enum render a TS literal union and const array.
type CallLogOperation string

const (
	// OperationCreate records an upstream task-submission call.
	// Value: "create". Write sites:
	//   - backend/assembly/workbench_worker.go:329 (create transport failure)
	//   - backend/assembly/workbench_worker.go:340 (create response parse failure)
	//   - backend/assembly/workbench_worker.go:349 (create succeeded)
	OperationCreate CallLogOperation = "create"

	// OperationPoll records an upstream task-status poll call.
	// Value: "poll". Write site:
	//   - backend/assembly/workbench_worker.go:703
	OperationPoll CallLogOperation = "poll"

	// OperationAgent records an agent-protocol model-step upstream call.
	// Value: "agent". Write site:
	//   - backend/assembly/agent_billing.go:390
	OperationAgent CallLogOperation = "agent"

	// OperationText records a text-protocol model-step create call.
	// Value: "text". Write site:
	//   - backend/assembly/agent_billing.go:430
	OperationText CallLogOperation = "text"
)

// operationValues returns the closed vocabulary in declaration order. The
// slice is built from the constants above on every call (there is no
// package-level mutable list), and each call gets a fresh copy the caller
// must not mutate.
func operationValues() []CallLogOperation {
	return []CallLogOperation{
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
		if string(op) == v {
			return true
		}
	}
	return false
}
