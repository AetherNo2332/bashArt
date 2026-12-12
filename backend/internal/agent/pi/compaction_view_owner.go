package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
)

// CompactionViewDetails is the worker wire contract, rather than an opaque map.
// Engine is only emitted by the native result, as in the original protocol.
type CompactionViewDetails struct {
	ProtocolVersion  string `json:"protocolVersion"`
	OperationID      string `json:"operationId"`
	SourceDigest     string `json:"sourceDigest"`
	CheckpointDigest string `json:"checkpointDigest"`
	Engine           string `json:"engine,omitempty"`
}

type CompactionView struct {
	OperationID       string                 `json:"operationId"`
	Status            string                 `json:"status"`
	Summary           string                 `json:"summary,omitempty"`
	FirstKeptEntryID  string                 `json:"firstKeptEntryId,omitempty"`
	TokensBefore      int                    `json:"tokensBefore,omitempty"`
	SourceDigest      string                 `json:"sourceDigest,omitempty"`
	CheckpointDigest  string                 `json:"checkpointDigest,omitempty"`
	Mode              string                 `json:"mode,omitempty"`
	Reason            string                 `json:"reason,omitempty"`
	Fallback          bool                   `json:"fallback,omitempty"`
	Details           *CompactionViewDetails `json:"details,omitempty"`
	SessionRevision   int64                  `json:"sessionRevision,omitempty"`
	NativePreparation json.RawMessage        `json:"nativePreparation,omitempty"`
	SummaryMaxTokens  int                    `json:"summaryMaxTokens,omitempty"`
	Usage             json.RawMessage        `json:"usage,omitempty"`
}

func CompactionViewFromEntry(entry CompactionCommitEntry, revision int64) *CompactionView {
	var details CompactionDetails
	_ = json.Unmarshal(entry.Details, &details)
	return &CompactionView{OperationID: details.OperationID, Status: "committed", Summary: entry.Summary,
		FirstKeptEntryID: entry.FirstKeptEntryID, TokensBefore: entry.TokensBefore, SourceDigest: details.SourceDigest,
		CheckpointDigest: details.CheckpointDigest, SessionRevision: revision,
		Details: &CompactionViewDetails{ProtocolVersion: details.ProtocolVersion, OperationID: details.OperationID,
			SourceDigest: details.SourceDigest, CheckpointDigest: details.CheckpointDigest}}
}

func FallbackCompactionView(boundary CompactionBoundary, checkpoint agentcontext.Checkpoint, reason string) (*CompactionView, error) {
	framed, err := agentcontext.Frame(checkpoint)
	if err != nil {
		return nil, err
	}
	view := compactionBoundaryView(boundary)
	view.Status, view.Summary, view.CheckpointDigest = "succeeded", framed, textDigest(framed)
	view.Mode, view.Reason, view.Fallback = "fallback", reason, true
	view.Details = compactionViewDetails(view, "")
	return view, nil
}

func NativeCompactionView(boundary CompactionBoundary, native *NativeCompaction) (*CompactionView, error) {
	if native == nil {
		return nil, ErrOwnerUnavailable
	}
	view := compactionBoundaryView(boundary)
	view.Status, view.NativePreparation, view.SummaryMaxTokens = "prepared", native.Preparation, native.MaxTokens
	if native.Checkpoint == nil {
		return view, nil
	}
	framed, err := agentcontext.Frame(*native.Checkpoint)
	if err != nil {
		return nil, err
	}
	view.Status, view.Summary, view.CheckpointDigest = "succeeded", framed, textDigest(framed)
	view.Mode, view.Reason, view.Fallback = native.Mode, native.Reason, native.Mode != "pi-native"
	view.Usage = native.Usage
	view.Details = compactionViewDetails(view, "pi-native")
	return view, nil
}

func compactionBoundaryView(boundary CompactionBoundary) *CompactionView {
	return &CompactionView{OperationID: boundary.OperationID, FirstKeptEntryID: boundary.FirstKeptEntryID,
		TokensBefore: boundary.TokensBefore, SourceDigest: boundary.SourceDigest, SessionRevision: boundary.SessionRevision}
}

func compactionViewDetails(view *CompactionView, engine string) *CompactionViewDetails {
	return &CompactionViewDetails{ProtocolVersion: CompactionProtocol, OperationID: view.OperationID,
		SourceDigest: view.SourceDigest, CheckpointDigest: view.CheckpointDigest, Engine: engine}
}
