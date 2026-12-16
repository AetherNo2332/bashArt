package api

import "errors"

var (
	ErrCapabilityUnsupported = errors.New("generation: capability is not supported by this profile")
	ErrCapabilityUnavailable = errors.New("generation: capability profile is missing or unavailable")
	ErrResolutionMismatch    = errors.New("generation: requested resolution is outside the 2.5% tolerance")
	ErrOperationUnsupported  = errors.New("generation: derived operation is not allowed by this profile")
	ErrInvalidReferences     = errors.New("generation: invalid reference input")
	ErrInvalidRequest        = errors.New("generation: invalid submission request")
	ErrPollTimeout           = errors.New("generation: polling timed out")
	ErrPollNotFound          = errors.New("generation: provider task not found too many times")
	ErrPollMalformed         = errors.New("generation: malformed provider responses exhausted")
	ErrCacheMiss             = errors.New("generation: cached capability profile not found")
)
