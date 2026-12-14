// Package errclass is the single error taxonomy of bashArt. Callers classify
// with errors.Is / ClassOf and never parse error strings; transports map a
// Class to a stable HTTP status. Pure types, no state.
package errclass

import (
	"errors"
	"net/http"
)

// Class is the stable error family.
type Class uint8

const (
	ClassInvalid Class = iota
	ClassUnauthenticated
	ClassDenied
	ClassNotFound
	ClassConflict
	ClassQuotaExceeded
	ClassRateLimited
	ClassUnavailable
	ClassInternal
)

func (c Class) String() string {
	switch c {
	case ClassInvalid:
		return "invalid"
	case ClassUnauthenticated:
		return "unauthenticated"
	case ClassDenied:
		return "denied"
	case ClassNotFound:
		return "not_found"
	case ClassConflict:
		return "conflict"
	case ClassQuotaExceeded:
		return "quota_exceeded"
	case ClassRateLimited:
		return "rate_limited"
	case ClassUnavailable:
		return "unavailable"
	case ClassInternal:
		return "internal"
	}
	return "internal"
}

// HTTPStatus is the stable transport mapping.
func (c Class) HTTPStatus() int {
	switch c {
	case ClassInvalid:
		return http.StatusBadRequest
	case ClassUnauthenticated:
		return http.StatusUnauthorized
	case ClassDenied:
		return http.StatusForbidden
	case ClassNotFound:
		return http.StatusNotFound
	case ClassConflict:
		return http.StatusConflict
	case ClassQuotaExceeded:
		return http.StatusPaymentRequired
	case ClassRateLimited:
		return http.StatusTooManyRequests
	case ClassUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// RetryableClass reports whether a retry can plausibly succeed.
func (c Class) RetryableClass() bool {
	return c == ClassRateLimited || c == ClassUnavailable
}

// ClassifiedError is a classified, code-carrying error.
type ClassifiedError struct {
	Class     Class
	Code      string
	Message   string
	Retryable bool
	Cause     error
}

func (e *ClassifiedError) Error() string {
	if e.Cause != nil {
		return e.Code + ": " + e.Message + ": " + e.Cause.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *ClassifiedError) Unwrap() error { return e.Cause }

// Wrap classifies err under class with a stable code and human message.
func Wrap(class Class, code, message string, cause error) error {
	return &ClassifiedError{Class: class, Code: code, Message: message, Retryable: class.RetryableClass(), Cause: cause}
}

// NewError is the no-cause constructor.
func NewError(class Class, code, message string) error {
	return Wrap(class, code, message, nil)
}

// Classify returns the classified error in the chain, if any.
func Classify(err error) (*ClassifiedError, bool) {
	var ce *ClassifiedError
	if errors.As(err, &ce) {
		return ce, true
	}
	return nil, false
}

// ClassOf returns the class of err, defaulting to ClassInternal.
func ClassOf(err error) Class {
	if ce, ok := Classify(err); ok {
		return ce.Class
	}
	return ClassInternal
}

// Code returns the stable code of err, or "" when unclassified.
func Code(err error) string {
	if ce, ok := Classify(err); ok {
		return ce.Code
	}
	return ""
}

// IsRetryable reports the retry hint of err (false when unclassified).
func IsRetryable(err error) bool {
	if ce, ok := Classify(err); ok {
		return ce.Retryable
	}
	return false
}

// Is reports whether err belongs to class.
func Is(err error, class Class) bool {
	if err == nil {
		return false
	}
	return ClassOf(err) == class
}
