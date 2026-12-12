package runtime

import (
	"yingce/backend/internal/model"
)

// CheckpointCodec is the typed state codec for one checkpoint shape.
// Decode must be pure: it validates and reconstructs state without writing.
// Encode stages every fallible encode before the caller publishes row indexes.
type CheckpointCodec[T any] interface {
	Decode(run *model.CloudAgentExecution) (T, error)
	Encode(run *model.CloudAgentExecution, state *T) error
}
