package workspace

import "errors"

// ErrIncompleteMemoryCall rejects scope-memory writes without a run/call identity.
var ErrIncompleteMemoryCall = errors.New("agent memory call identity is incomplete")

// ValidateMemoryCall requires both the run and tool-call identity so a retried
// write can be recognized by its durable idempotency key.
func ValidateMemoryCall(runID, callID string) error {
	if runID == "" || callID == "" {
		return ErrIncompleteMemoryCall
	}
	return nil
}
