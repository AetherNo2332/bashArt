package api

import "errors"

var (
	ErrInvalidRequest   = errors.New("provider: invalid provider request")
	ErrInvalidResponse  = errors.New("provider: invalid upstream response")
	ErrUnsupportedKind  = errors.New("provider: unsupported provider kind")
	ErrResponseTooLarge = errors.New("provider: upstream response exceeds 64 MiB")
	ErrUpstreamStatus   = errors.New("provider: upstream returned an error status")
)
