package runops

// LeaseAttempt binds one call and the original run revision. Snapshot returns a
// restore closure bound to the shared codec, including all non-JSON fields.
type LeaseAttempt interface {
	Presence()
	GuardedWrite() bool
	Snapshot() (func(error) error, error)
	Attempt() error
	EditLease(error) bool
}

func ExecuteWithEditLease(operation LeaseAttempt) error {
	if missing(operation) {
		return ErrUnavailable
	}
	operation.Presence()
	if !operation.GuardedWrite() {
		return operation.Attempt()
	}
	restore, err := operation.Snapshot()
	if err != nil {
		return err
	}
	if restore == nil {
		return ErrUnavailable
	}
	err = operation.Attempt()
	if !operation.EditLease(err) {
		return err
	}
	// Attempt has already returned, so its transaction has rolled back. Only now
	// can the original CAS acknowledge the lease refusal in a separate checkpoint.
	return restore(err)
}
