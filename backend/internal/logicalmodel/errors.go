package logicalmodel

import "errors"

var (
	// ErrNotFound is returned by Store implementations when a requested model
	// fact does not exist.
	ErrNotFound = errors.New("logical model fact not found")

	// ErrInvalidQuoteInput marks quote facts that cannot be priced.
	ErrInvalidQuoteInput = errors.New("invalid logical model quote input")

	// ErrModelNotFound and ErrNoAvailableRoute are stable domain sentinels for
	// callers that need to distinguish lookup and routing failures.
	ErrModelNotFound     = errors.New("logical model not found")
	ErrNoAvailableRoute  = errors.New("logical model has no available route")
	ErrInvalidBundleData = errors.New("invalid logical model bundle")
)
