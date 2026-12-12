package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// RequestedCompaction is the Pi-owned part of a pending context operation.
// Pressure measurements used by the legacy compactor are deliberately absent.
type RequestedCompaction struct {
	Status           string                   `json:"status"`
	SourceBytes      int                      `json:"sourceBytes"`
	TurnCount        int                      `json:"turnCount"`
	OperationID      string                   `json:"piOperationId,omitempty"`
	SourceDigest     string                   `json:"piSourceDigest,omitempty"`
	SessionRevision  int64                    `json:"piSessionRevision,omitempty"`
	SourceLeafID     string                   `json:"piSourceLeafId,omitempty"`
	FirstKeptEntryID string                   `json:"piFirstKeptEntryId,omitempty"`
	FirstKeptIndex   int                      `json:"piFirstKeptIndex,omitempty"`
	Reason           string                   `json:"piReason,omitempty"`
	WillRetry        bool                     `json:"piWillRetry,omitempty"`
	TokensBefore     int                      `json:"piTokensBefore,omitempty"`
	Native           *NativeCompaction        `json:"piNative,omitempty"`
	Fallback         *agentcontext.Checkpoint `json:"piFallbackCheckpoint,omitempty"`
	FallbackReason   string                   `json:"piFallbackReason,omitempty"`
	Resume           bool                     `json:"resume,omitempty"`
}

type CompactionRequestPlan struct {
	Checkpoint agentruntime.Checkpoint
	Event      CompactionRequestedEvent
	// Preparation is intentionally excluded from checkpoint JSON. The codec
	// adapter must retain this hydrated value for its frozen-preparation store.
	Native *NativeCompaction
}

// RequestCompactionCheckpoint builds the durable request and fallback from the
// same projected branch. The caller has already applied BeginCompaction's gate.
// Messages may carry caller-owned interjection source tags; source metadata is
// still read from the verified branch projection.
func RequestCompactionCheckpoint(checkpoint agentruntime.Checkpoint, input CompactionStart, session CompactionSession, operationID string, sourceRaw, messages json.RawMessage, native *NativeCompaction, nativeFallback string, maxTokens int, fallback func(agentruntime.Checkpoint) (agentcontext.Checkpoint, error)) (CompactionRequestPlan, error) {
	var source struct {
		SourceBytes        int
		CompactedTurnCount int
		SourceDigest       string
		FirstKeptEntryID   string
		FirstKeptIndex     int
	}
	if err := json.Unmarshal(sourceRaw, &source); err != nil {
		return CompactionRequestPlan{}, err
	}
	var projected []json.RawMessage
	if err := json.Unmarshal(messages, &projected); err != nil {
		return CompactionRequestPlan{}, err
	}
	if operationID == "" || source.FirstKeptIndex < 0 || source.FirstKeptIndex > len(projected) {
		return CompactionRequestPlan{}, kernel.BadAuthRequest("Pi 压缩上下文无效")
	}
	next, err := patchCheckpoint(checkpoint, checkpointValue{path: []string{"canonical", "messages"}, value: projected})
	if err != nil {
		return CompactionRequestPlan{}, err
	}
	request := RequestedCompaction{Status: "requested", SourceBytes: source.SourceBytes, TurnCount: source.CompactedTurnCount, Resume: true,
		OperationID: operationID, SourceDigest: source.SourceDigest, SessionRevision: session.Revision, SourceLeafID: session.ActiveLeafID,
		FirstKeptEntryID: source.FirstKeptEntryID, FirstKeptIndex: source.FirstKeptIndex, Reason: input.Reason, WillRetry: input.WillRetry, TokensBefore: input.TokensBefore}
	if native != nil {
		copy := *native
		copy.MaxTokens = maxTokens
		request.Native = &copy
	} else {
		if fallback == nil {
			return CompactionRequestPlan{}, ErrOwnerUnavailable
		}
		value, err := fallback(next)
		if err != nil {
			return CompactionRequestPlan{}, err
		}
		value.CompactedTurnCount = request.TurnCount
		request.Fallback = &value
		request.FallbackReason = "Pi 未提供有效原生压缩边界，已使用服务端裁切检查点"
	}
	next, err = patchCheckpoint(next, fieldValue("contextCompaction", request))
	return CompactionRequestPlan{Checkpoint: next, Native: request.Native, Event: CompactionRequested(input, operationID, source.SourceDigest, source.SourceBytes, source.CompactedTurnCount, len(projected)-source.FirstKeptIndex, native != nil, nativeFallback)}, err
}

// PreparedNativeSource adopts the validated native boundary in the source,
// eliminating the caller's second preparation decode and boundary decision.
func PreparedNativeSource(raw json.RawMessage, tokens int, sourceRaw json.RawMessage, branch []CompactionEntry) (*NativeCompaction, json.RawMessage, error) {
	native, err := PrepareNativeCompaction(raw, tokens, sourceRaw, branch)
	if err != nil {
		return nil, nil, err
	}
	var prep NativePreparation
	if err := json.Unmarshal(native.Preparation, &prep); err != nil {
		return nil, nil, err
	}
	var source cloudAgentPiCompactionSource
	if err := json.Unmarshal(sourceRaw, &source); err != nil {
		return nil, nil, err
	}
	index, err := cloudAgentNativeCompactionKeptIndex(PreparationMetadata{FirstKeptEntryID: prep.FirstKeptEntryID}, &source, branch)
	if err != nil {
		return nil, nil, err
	}
	source.FirstKeptEntryID, source.FirstKeptIndex = prep.FirstKeptEntryID, index
	next, err := json.Marshal(source)
	return native, next, err
}

// ResolveCompactionView centralizes completed-entry precedence and selection of
// native versus fallback pending state. Terminal handling stays at the lease.
func ResolveCompactionView(checkpoint agentruntime.Checkpoint, operationID string, entries []json.RawMessage, revision int64, hydratedNative *NativeCompaction) (*CompactionView, error) {
	if entry, found := FindCompactionEntry(entries, operationID); found {
		return CompactionViewFromEntry(entry, revision), nil
	}
	var view struct {
		Pending *RequestedCompaction `json:"contextCompaction"`
	}
	if err := json.Unmarshal(checkpoint.Raw, &view); err != nil {
		return nil, err
	}
	c := view.Pending
	if c == nil || c.OperationID != operationID {
		return nil, kernel.NotFound("Pi 压缩操作不存在")
	}
	boundary := CompactionBoundary{OperationID: c.OperationID, SourceLeafID: c.SourceLeafID, FirstKeptEntryID: c.FirstKeptEntryID,
		SourceDigest: c.SourceDigest, SessionRevision: c.SessionRevision, TokensBefore: c.TokensBefore}
	if c.Native != nil {
		if hydratedNative == nil || hydratedNative.PreparationDigest != c.Native.PreparationDigest {
			return nil, ErrOwnerUnavailable
		}
		return NativeCompactionView(boundary, hydratedNative)
	}
	if c.Fallback != nil {
		return FallbackCompactionView(boundary, *c.Fallback, c.FallbackReason)
	}
	return nil, kernel.NotFound("Pi 压缩检查点不存在")
}
