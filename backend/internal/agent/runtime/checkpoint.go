package runtime

import "encoding/json"

// Checkpoint is an opaque, durable state envelope owned by its host codec.
// Agent use cases read only their typed view; changes use compared patches.
type Checkpoint struct {
	UserID, RunID string
	Revision      int64
	LeaseOwner    string
	LeaseEpoch    int64
	Raw           json.RawMessage
}
