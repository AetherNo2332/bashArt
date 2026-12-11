// Package porterror keeps one capability classification and its persistence
// cause visible through the same adapter error. Store adapters live outside
// the capability packages, so they need the shared wrapper instead of each
// defining a private error type.
package porterror

import "errors"

// Error preserves the original cause text while exposing both the capability
// kind and the persistence cause to Is/As.
type Error struct{ kind, cause error }

func (e *Error) Error() string        { return e.cause.Error() }
func (e *Error) Unwrap() error        { return e.cause }
func (e *Error) Is(target error) bool { return errors.Is(e.kind, target) }

// Classify returns nil for a nil cause and never hides the persistence error.
func Classify(kind, cause error) error {
	if cause == nil {
		return nil
	}
	return &Error{kind: kind, cause: cause}
}
