package api

import "errors"

// Classified error sentinels. Callers match with errors.Is.
var (
	ErrInvalidTopic = errors.New("eventbus: topic must be non-empty")
)
