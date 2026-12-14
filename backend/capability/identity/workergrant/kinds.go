package workergrant

// Grant kinds. The identity module sets them, the worker checks them.
const (
	RunLeaseKind  = "run_lease"
	TaskGrantKind = "task_grant"
)
