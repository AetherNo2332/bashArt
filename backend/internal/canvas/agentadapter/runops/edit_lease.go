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

// LeaseAttemptPorts lets the composition root supply the state codec while the
// rollback/CAS ordering stays in ExecuteWithEditLease.
type LeaseAttemptPorts struct {
	Presence     func()
	GuardedWrite func() bool
	Snapshot     func() (func(error) error, error)
	Attempt      func() error
	EditLease    func(error) bool
}

type leaseAttempt struct{ ports LeaseAttemptPorts }

func NewLeaseAttempt(ports LeaseAttemptPorts) LeaseAttempt {
	return leaseAttempt{ports: ports}
}

func (a leaseAttempt) Presence() {
	if a.ports.Presence != nil {
		a.ports.Presence()
	}
}
func (a leaseAttempt) GuardedWrite() bool {
	return a.ports.GuardedWrite != nil && a.ports.GuardedWrite()
}
func (a leaseAttempt) Snapshot() (func(error) error, error) {
	if a.ports.Snapshot == nil {
		return nil, ErrUnavailable
	}
	return a.ports.Snapshot()
}
func (a leaseAttempt) Attempt() error {
	if a.ports.Attempt == nil {
		return ErrUnavailable
	}
	return a.ports.Attempt()
}
func (a leaseAttempt) EditLease(err error) bool {
	return a.ports.EditLease != nil && a.ports.EditLease(err)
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
