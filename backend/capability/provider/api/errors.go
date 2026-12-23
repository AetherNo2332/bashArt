package api

import "errors"

var (
	ErrInvalidRequest   = errors.New("provider: invalid provider request")
	ErrInvalidResponse  = errors.New("provider: invalid upstream response")
	ErrUnsupportedKind  = errors.New("provider: unsupported provider kind")
	ErrResponseTooLarge = errors.New("provider: upstream response exceeds 64 MiB")
	ErrUpstreamStatus   = errors.New("provider: upstream returned an error status")

	// ErrInvalidPolicy rejects a provider outbound policy document that fails
	// range validation before it is persisted.
	ErrInvalidPolicy = errors.New("provider: invalid policy")
	// ErrPolicyStoreUnavailable reports that no policy store was injected for a
	// write or reset of the provider outbound policy.
	ErrPolicyStoreUnavailable = errors.New("provider: policy store unavailable")
)
