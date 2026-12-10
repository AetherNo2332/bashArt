package bootstrap

import "errors"

// Preserve the original public text and expose both classifications to Is/As.
type step17PortError struct{ kind, cause error }

func (e *step17PortError) Error() string        { return e.cause.Error() }
func (e *step17PortError) Unwrap() error        { return e.cause }
func (e *step17PortError) Is(target error) bool { return errors.Is(e.kind, target) }

func step17Classify(kind, cause error) error {
	if cause == nil {
		return nil
	}
	return &step17PortError{kind: kind, cause: cause}
}
