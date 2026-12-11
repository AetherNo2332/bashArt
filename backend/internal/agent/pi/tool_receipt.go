package pi

import (
	"encoding/json"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ToolAdvanceResultFacts is the loaded checkpoint view used to answer a worker
// advance request. Receipt keeps the exact durable tool result when present.
type ToolAdvanceResultFacts struct {
	CallID                string
	Terminal              bool
	LegacyGenerationsWait bool
	Receipt               *ToolReceipt
}

// ResolveToolAdvanceResult preserves the receipt/terminal/pending ordering the
// worker depends on; the caller only loads and decodes the run.
func ResolveToolAdvanceResult(f ToolAdvanceResultFacts) *ToolReceipt {
	if f.Receipt != nil {
		f.Receipt.Terminated = f.Terminal
		return f.Receipt
	}
	if f.Terminal {
		return &ToolReceipt{CallID: f.CallID, Terminated: true}
	}
	if f.LegacyGenerationsWait {
		return &ToolReceipt{CallID: f.CallID, Pending: true, Suspended: true}
	}
	return &ToolReceipt{CallID: f.CallID, Pending: true}
}

// ToolBatchReadRule rejects a native Skill read inside a canvas tool batch
// before the batch is admitted or persisted.
func ToolBatchReadRule(nativeSkills bool, names []string) error {
	if !nativeSkills {
		return nil
	}
	for _, name := range names {
		if name == "read" {
			return kernel.Forbidden("native Skill read does not use a canvas tool batch")
		}
	}
	return nil
}

// HistoricalRunFacts is the persisted identity needed for historical receipt
// replay; it deliberately carries no runtime state.
type HistoricalRunFacts struct {
	Engine, Status, ID, ConversationID string
}

// HistoricalRunEligible requires a terminal Pi run in the same conversation.
func HistoricalRunEligible(row, current HistoricalRunFacts) bool {
	return row.Engine == "pi" && agentruntime.TerminalStatus(row.Status) &&
		kernel.FirstNonEmpty(row.ConversationID, row.ID) == kernel.FirstNonEmpty(current.ConversationID, current.ID)
}

// HistoricalFinishView projects one previous run's admitted calls into finish
// receipts. The receipt callback keeps the canonical message lookup in caller
// state; the owner decides which calls may contribute a historical receipt.
func HistoricalFinishView(assistantEntryID string, calls []HistoricalFinishCall, receipt func(string) *ToolReceipt) *HistoricalFinishState {
	view := &HistoricalFinishState{AssistantEntryID: assistantEntryID}
	for _, call := range calls {
		item := call
		if receipt != nil {
			item.Receipt = nil
			if found := receipt(call.ID); found != nil {
				item.Receipt = &HistoricalToolReceipt{Result: found.Result, IsError: found.IsError}
			}
		}
		view.Calls = append(view.Calls, item)
	}
	return view
}

// ControlResponse is the worker control projection. PendingInterjections must
// stay a nil/non-nil discriminator: a nil slice keeps the legacy status-only
// response even when compaction is present.
type ControlResponse struct {
	Status                   string                    `json:"status"`
	PendingInterjections     []PendingInterjection     `json:"pendingInterjections"`
	PendingContextCompaction *PendingContextCompaction `json:"pendingContextCompaction"`
}

func EncodeControlResponse(status string, pending []PendingInterjection, compaction *PendingContextCompaction) (json.RawMessage, error) {
	if pending == nil {
		return json.Marshal(struct {
			Status string `json:"status"`
		}{Status: status})
	}
	return json.Marshal(ControlResponse{Status: status, PendingInterjections: pending, PendingContextCompaction: compaction})
}

// CLIEnvelope keeps the CLI journal and transcript separate from the row JSON
// tags. It is the shared codec the CLI checkpoint adapter delegates to.
type CLIEnvelope struct {
	Row        *model.CloudAgentExecution      `json:"row"`
	Journal    []model.CloudAgentEventRecord   `json:"journal"`
	Transcript []model.CloudAgentMessageRecord `json:"transcript"`
}

func DecodeCLIEnvelope(raw json.RawMessage) (CLIEnvelope, error) {
	var envelope CLIEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return CLIEnvelope{}, err
	}
	return envelope, nil
}

// RowRecord restores the journal/transcript columns omitted by row JSON tags.
func (e CLIEnvelope) RowRecord() *model.CloudAgentExecution {
	if e.Row == nil {
		return nil
	}
	e.Row.Journal, e.Row.Transcript = e.Journal, e.Transcript
	return e.Row
}

func EncodeCLIEnvelope(row *model.CloudAgentExecution) (json.RawMessage, error) {
	return json.Marshal(CLIEnvelope{Row: row, Journal: row.Journal, Transcript: row.Transcript})
}
