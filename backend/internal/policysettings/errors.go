// Package policysettings owns the safe read/write contract for one
// system_settings row: registered key, default value, strict decoding,
// validation, revision/CAS and an audit hook. It is a leaf package and must
// only import the standard library.
package policysettings

import "fmt"

// ErrInvalidSetting reports a stored or submitted value that failed strict
// decoding or validation. It never carries the raw value, so secrets and
// operator payloads cannot leak through error text.
type ErrInvalidSetting struct {
	Key   string
	Field string
	Cause error
}

func (e *ErrInvalidSetting) Error() string {
	if e == nil {
		return ""
	}
	if e.Field != "" {
		return fmt.Sprintf("setting %q field %q is invalid", e.Key, e.Field)
	}
	return fmt.Sprintf("setting %q is invalid", e.Key)
}

func (e *ErrInvalidSetting) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ErrRevisionConflict reports a failed compare-and-swap. CurrentRevision is
// safe to project into HTTP 409 details.
type ErrRevisionConflict struct {
	Key              string
	ExpectedRevision int64
	CurrentRevision  int64
}

func (e *ErrRevisionConflict) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("setting %q revision conflict: expected %d, current %d", e.Key, e.ExpectedRevision, e.CurrentRevision)
}

// ErrUnknownSetting reports a key that is not registered.
type ErrUnknownSetting struct {
	Key string
}

func (e *ErrUnknownSetting) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("setting %q is not registered", e.Key)
}

// ErrStoreUnavailable wraps a storage failure. Public messages must stay
// generic; the cause may carry DSN details and must not be rendered.
type ErrStoreUnavailable struct {
	Cause error
}

func (e *ErrStoreUnavailable) Error() string {
	if e == nil {
		return ""
	}
	return "setting store unavailable"
}

func (e *ErrStoreUnavailable) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}
