package pi

import agentcontext "yingce/backend/internal/agent/context"

// ContextCompaction is the persisted Pi context-compaction state carried by a
// cloud-agent run checkpoint. It lives in the Pi domain so the composition root
// only aliases it; JSON keys stay compatible with existing runs.
type ContextCompaction struct {
	Status               string                   `json:"status"`
	SourceBytes          int                      `json:"sourceBytes"`
	TurnCount            int                      `json:"turnCount"`
	PiOperationID        string                   `json:"piOperationId,omitempty"`
	PiSourceDigest       string                   `json:"piSourceDigest,omitempty"`
	PiSessionRevision    int64                    `json:"piSessionRevision,omitempty"`
	PiSourceLeafID       string                   `json:"piSourceLeafId,omitempty"`
	PiFirstKeptEntryID   string                   `json:"piFirstKeptEntryId,omitempty"`
	PiFirstKeptIndex     int                      `json:"piFirstKeptIndex,omitempty"`
	PiReason             string                   `json:"piReason,omitempty"`
	PiWillRetry          bool                     `json:"piWillRetry,omitempty"`
	PiTokensBefore       int                      `json:"piTokensBefore,omitempty"`
	PiNative             *NativeCompaction        `json:"piNative,omitempty"`
	PiFallbackCheckpoint *agentcontext.Checkpoint `json:"piFallbackCheckpoint,omitempty"`
	PiFallbackReason     string                   `json:"piFallbackReason,omitempty"`
	Resume               bool                     `json:"resume,omitempty"`
	ProjectedTokens      int                      `json:"projectedTokens,omitempty"`
	UsableInputTokens    int                      `json:"usableInputTokens,omitempty"`
	Ratio                float64                  `json:"ratio,omitempty"`
	TokenSource          string                   `json:"tokenSource,omitempty"`
}
