package workerhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"bashart/backend/foundation/agentprotocol"
)

type modelStepResultFrame struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	StepID   string `json:"step_id"`
	Status   string `json:"status"`
	Message  struct {
		Text      string `json:"text"`
		ToolCalls []any  `json:"tool_calls"`
	} `json:"message"`
	Usage            ModelUsage `json:"usage"`
	StopReason       string     `json:"stop_reason"`
	CostMicrocredits int64      `json:"cost_microcredits"`
}

type terminalResultFrame struct {
	Type      string `json:"type"`
	Protocol  string `json:"protocol"`
	Status    string `json:"status"`
	Duplicate bool   `json:"duplicate"`
}

type eventsResultFrame struct {
	Type      string `json:"type"`
	Protocol  string `json:"protocol"`
	Accepted  int    `json:"accepted"`
	LatestSeq int64  `json:"latest_seq"`
}

type compactionResultFrame struct {
	Type         string `json:"type"`
	Protocol     string `json:"protocol"`
	CompactionID string `json:"compaction_id"`
	Status       string `json:"status"`
	CheckpointID string `json:"checkpoint_id,omitempty"`
}

type toolBatchResultFrame struct {
	Type      string              `json:"type"`
	Protocol  string              `json:"protocol"`
	BatchID   string              `json:"batch_id"`
	Decisions []ToolBatchDecision `json:"decisions"`
	NextIndex int64               `json:"next_index"`
}

type toolAdvanceResultFrame struct {
	Type      string        `json:"type"`
	Protocol  string        `json:"protocol"`
	BatchID   string        `json:"batch_id"`
	Status    string        `json:"status"`
	Results   []ToolResult  `json:"results"`
	NextIndex int64         `json:"next_index"`
	Approval  *ToolApproval `json:"approval,omitempty"`
}

// serveWriteFrame routes the six write frames. model-step, terminal, events and
// compaction call their real service methods when implemented; tool-batch and
// tool-advance remain on the conservative guard + stop-error path until R09.
func (h *Handler) serveWriteFrame(w http.ResponseWriter, ctx context.Context, workerID, frameType string, body []byte) {
	switch frameType {
	case agentprotocol.TypeModelStepRequest:
		var req ModelStepRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid model-step frame")
			return
		}
		svc, ok := h.service.(ModelStepService)
		if !ok {
			writeError(w, agentprotocol.CodeInternal, "model-step capability is not enabled by this control service")
			return
		}
		res, err := svc.ModelStep(ctx, workerID, req)
		if err != nil {
			h.fail(w, err)
			return
		}
		frame := modelStepResultFrame{Type: agentprotocol.TypeModelStepResult, Protocol: agentprotocol.Protocol,
			StepID: res.StepID, Status: res.Status, Usage: res.Usage, StopReason: res.StopReason,
			CostMicrocredits: res.CostMicrocredits}
		frame.Message.Text = res.Text
		frame.Message.ToolCalls = append([]any{}, res.ToolCalls...)
		writeJSON(w, frame)
	case agentprotocol.TypeTerminalRequest:
		var req TerminalRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid terminal frame")
			return
		}
		svc, ok := h.service.(TerminalService)
		if !ok {
			writeError(w, agentprotocol.CodeInternal, "terminal capability is not enabled by this control service")
			return
		}
		res, err := svc.Terminal(ctx, workerID, req)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, terminalResultFrame{Type: agentprotocol.TypeTerminalResult, Protocol: agentprotocol.Protocol,
			Status: res.Status, Duplicate: res.Duplicate})
	case agentprotocol.TypeEventsRequest:
		var req EventsRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid events frame")
			return
		}
		svc, ok := h.service.(EventsService)
		if !ok {
			writeError(w, agentprotocol.CodeInternal, "events capability is not enabled by this control service")
			return
		}
		res, err := svc.Events(ctx, workerID, req)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, eventsResultFrame{Type: agentprotocol.TypeEventsResult, Protocol: agentprotocol.Protocol,
			Accepted: res.Accepted, LatestSeq: res.LatestSeq})
	case agentprotocol.TypeCompactionRequest:
		var req CompactionRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid compaction frame")
			return
		}
		svc, ok := h.service.(CompactionService)
		if !ok {
			writeError(w, agentprotocol.CodeInternal, "compaction capability is not enabled by this control service")
			return
		}
		res, err := svc.Compaction(ctx, workerID, req)
		if err != nil {
			h.fail(w, err)
			return
		}
		writeJSON(w, compactionResultFrame{Type: agentprotocol.TypeCompactionResult, Protocol: agentprotocol.Protocol,
			CompactionID: res.CompactionID, Status: res.Status, CheckpointID: res.CheckpointID})
	case agentprotocol.TypeToolBatchRequest:
		var req ToolBatchRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid tool-batch frame")
			return
		}
		if svc, ok := h.service.(ToolBatchService); ok {
			res, err := svc.ToolBatch(ctx, workerID, req)
			if err != nil {
				h.fail(w, err)
				return
			}
			writeJSON(w, toolBatchResultFrame{Type: agentprotocol.TypeToolBatchResult, Protocol: agentprotocol.Protocol,
				BatchID: res.BatchID, Decisions: res.Decisions, NextIndex: res.NextIndex})
			return
		}
		h.guardUnimplementedWrite(w, ctx, workerID, body)
	case agentprotocol.TypeToolAdvanceRequest:
		var req ToolAdvanceRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, agentprotocol.CodeInvalidFrame, "invalid tool-advance frame")
			return
		}
		if svc, ok := h.service.(ToolAdvanceService); ok {
			res, err := svc.ToolAdvance(ctx, workerID, req)
			if err != nil {
				h.fail(w, err)
				return
			}
			writeJSON(w, toolAdvanceResultFrame{Type: agentprotocol.TypeToolAdvanceResult, Protocol: agentprotocol.Protocol,
				BatchID: res.BatchID, Status: res.Status, Results: res.Results, NextIndex: res.NextIndex, Approval: res.Approval})
			return
		}
		h.guardUnimplementedWrite(w, ctx, workerID, body)
	default:
		writeError(w, agentprotocol.CodeInvalidFrame, "unsupported write frame")
	}
}

func (h *Handler) guardUnimplementedWrite(w http.ResponseWriter, ctx context.Context, workerID string, body []byte) {
	var req leaseRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, agentprotocol.CodeInvalidFrame, "invalid write frame")
		return
	}
	guard, ok := h.service.(WriteGuard)
	if !ok {
		writeError(w, agentprotocol.CodeInternal, "write frame is not enabled by this control service")
		return
	}
	if err := guard.GuardWrite(ctx, workerID, req.Lease); err != nil {
		h.fail(w, err)
		return
	}
	writeError(w, agentprotocol.CodeInternal, "write capability is not implemented by this control service")
}
