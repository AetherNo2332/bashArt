package workerhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/agent/store"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
)

// ModelStepRequest is one validated model-step.request frame. Request is the
// opaque model request object validated by agentprotocol.
type ModelStepRequest struct {
	Lease     Lease           `json:"lease"`
	StepID    string          `json:"step_id"`
	StepIndex int64           `json:"step_index"`
	Request   json.RawMessage `json:"request"`
}

// ModelUsage is the worker-visible usage of one model step.
type ModelUsage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
}

// ModelStepResult is the model-step.result payload (without type/protocol).
type ModelStepResult struct {
	StepID           string     `json:"step_id"`
	Status           string     `json:"status"`
	Text             string     `json:"text"`
	ToolCalls        []any      `json:"tool_calls"`
	Usage            ModelUsage `json:"usage"`
	StopReason       string     `json:"stop_reason"`
	CostMicrocredits int64      `json:"cost_microcredits"`
}

// ModelStepInput is the trusted server-side input to the Go model port. Owner,
// run and model come from the durable lease/snapshot, never from the frame.
type ModelStepInput struct {
	WorkerID        string
	OwnerUserID     string
	RunID           string
	StepID          string
	StepIndex       int64
	ModelID         string
	MaxOutputTokens int64
	RequestJSON     []byte
}

// ModelStepOutput is the settled result of one model step.
type ModelStepOutput struct {
	StepID           string
	Text             string
	ToolCalls        []map[string]any
	Usage            ModelUsage
	StopReason       string
	CostMicrocredits int64
}

// ModelStepRunner is the Task+Billing+provider port implemented by assembly.
// It must be idempotent for (OwnerUserID, RunID, StepID) and reject a different
// request for the same step id.
type ModelStepRunner interface {
	ModelStep(ctx context.Context, in ModelStepInput) (ModelStepOutput, error)
}

// TerminalRequest is one validated terminal.request frame.
type TerminalRequest struct {
	Lease     Lease        `json:"lease"`
	Status    string       `json:"status"`
	FinalText string       `json:"final_text"`
	Error     *TerminalErr `json:"error"`
	Usage     *TerminalUse `json:"usage"`
}

type TerminalErr struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

type TerminalUse struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
}

// TerminalResult is the terminal.result payload.
type TerminalResult struct {
	Status    string `json:"status"`
	Duplicate bool   `json:"duplicate"`
}

// EventsRequest is one validated events.request frame.
type EventsRequest struct {
	Lease  Lease               `json:"lease"`
	Events []store.WorkerEvent `json:"events"`
}

// EventsResult is the events.result payload.
type EventsResult struct {
	Accepted  int   `json:"accepted"`
	LatestSeq int64 `json:"latest_seq"`
}

// CompactionCheckpoint is the wire checkpoint shape.
type CompactionCheckpoint struct {
	Summary              string `json:"summary"`
	ReplacesThroughIndex int64  `json:"replaces_through_index"`
	TokensBefore         int64  `json:"tokens_before"`
	TokensAfter          int64  `json:"tokens_after"`
}

// CompactionRequest is one validated compaction.request frame.
type CompactionRequest struct {
	Lease        Lease                `json:"lease"`
	CompactionID string               `json:"compaction_id"`
	Reason       string               `json:"reason"`
	Checkpoint   CompactionCheckpoint `json:"checkpoint"`
}

// CompactionResult is the compaction.result payload.
type CompactionResult struct {
	CompactionID string `json:"compaction_id"`
	Status       string `json:"status"`
	CheckpointID string `json:"checkpoint_id,omitempty"`
}

// ModelStepService is the optional real implementation of model-step.
type ModelStepService interface {
	ModelStep(ctx context.Context, workerID string, req ModelStepRequest) (ModelStepResult, error)
}

// TerminalService is the optional real implementation of terminal.
type TerminalService interface {
	Terminal(ctx context.Context, workerID string, req TerminalRequest) (TerminalResult, error)
}

// EventsService is the optional real implementation of events.
type EventsService interface {
	Events(ctx context.Context, workerID string, req EventsRequest) (EventsResult, error)
}

// CompactionService is the optional real implementation of compaction.
type CompactionService interface {
	Compaction(ctx context.Context, workerID string, req CompactionRequest) (CompactionResult, error)
}

type runSnapshotModel struct {
	RunID       string `json:"run_id"`
	OwnerUserID string `json:"owner_user_id"`
	Model       struct {
		ID              string `json:"id"`
		MaxOutputTokens int64  `json:"max_output_tokens"`
	} `json:"model"`
	Tools []json.RawMessage `json:"tools"`
}

// ModelStep is the real Go model port. It reads the frozen snapshot's model
// limits, canonicalizes the request (including the default/limited max output
// tokens), and delegates Task/Billing/provider execution to the injected
// runner. The runner owns the durable step id + input fingerprint binding.
func (c *StoreControl) ModelStep(ctx context.Context, workerID string, req ModelStepRequest) (ModelStepResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return ModelStepResult{}, err
	}
	if runTerminal(run.Status) {
		return ModelStepResult{}, terminalLeaseError()
	}
	if c.modelSteps == nil {
		return ModelStepResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: "model-step port is not wired"}
	}
	raw, err := c.store.GetRunSnapshot(ctx, fenced.UserID, req.Lease.RunID)
	if err != nil {
		return ModelStepResult{}, controlError(err)
	}
	var snap runSnapshotModel
	if err := json.Unmarshal([]byte(raw), &snap); err != nil || snap.RunID != run.ID ||
		snap.OwnerUserID != fenced.UserID || strings.TrimSpace(snap.Model.ID) == "" || snap.Model.MaxOutputTokens < 1 {
		return ModelStepResult{}, &FrameError{Code: agentprotocol.CodeDefinitionMismatch, Message: "frozen snapshot has no valid model limits"}
	}
	canonical, err := canonicalModelRequest(req.Request, snap.Model.MaxOutputTokens, snap.Tools)
	if err != nil {
		return ModelStepResult{}, &FrameError{Code: agentprotocol.CodeInvalidValue, Message: err.Error()}
	}
	out, err := c.modelSteps.ModelStep(ctx, ModelStepInput{
		WorkerID: workerID, OwnerUserID: fenced.UserID, RunID: req.Lease.RunID,
		StepID: req.StepID, StepIndex: req.StepIndex, ModelID: snap.Model.ID,
		MaxOutputTokens: snap.Model.MaxOutputTokens, RequestJSON: canonical,
	})
	if err != nil {
		return ModelStepResult{}, err
	}
	if out.StepID != req.StepID {
		return ModelStepResult{}, &FrameError{Code: agentprotocol.CodeInvalidFrame, Message: "model-step runner returned an invalid result"}
	}
	stop := out.StopReason
	if stop == "" {
		stop = "stop"
	}
	if stop != "stop" && stop != "length" && stop != "tool_use" {
		return ModelStepResult{}, &FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model-step runner returned an unsupported stop reason"}
	}
	toolCalls := make([]any, 0, len(out.ToolCalls))
	for _, call := range out.ToolCalls {
		toolCalls = append(toolCalls, call)
	}
	if len(toolCalls) > 0 && stop == "stop" {
		stop = "tool_use"
	}
	return ModelStepResult{
		StepID: out.StepID, Status: "completed", Text: out.Text, ToolCalls: toolCalls,
		Usage: out.Usage, StopReason: stop, CostMicrocredits: out.CostMicrocredits,
	}, nil
}

// canonicalModelRequest enforces the frozen model limits on one request and
// returns a key-sorted JSON encoding so the Task input fingerprint is stable.
// The tools field is a list of frozen tool names (the protocol shape); it is
// kept in the canonical request for the model port. Tool definitions and tool
// calls require the provider's optional AgentAdapter facet (reported to the
// integration owner); the plain text adapters ignore names they cannot bind.
func canonicalModelRequest(raw json.RawMessage, frozenMax int64, frozenTools []json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, fmt.Errorf("model request must be a JSON object")
	}
	if tools, ok := obj["tools"]; ok {
		if list, ok := tools.([]any); !ok {
			return nil, fmt.Errorf("model request tools must be an array")
		} else {
			byName := make(map[string]json.RawMessage, len(frozenTools))
			for _, rawTool := range frozenTools {
				var spec struct {
					Name string `json:"name"`
				}
				if err := json.Unmarshal(rawTool, &spec); err != nil || strings.TrimSpace(spec.Name) == "" {
					return nil, fmt.Errorf("frozen snapshot contains an invalid tool spec")
				}
				byName[spec.Name] = rawTool
			}
			resolved := make([]json.RawMessage, 0, len(list))
			for _, item := range list {
				name, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("model request tools must be tool name strings")
				}
				spec, ok := byName[name]
				if !ok {
					return nil, fmt.Errorf("model request tool %q is not in the frozen catalog", name)
				}
				resolved = append(resolved, spec)
			}
			if len(resolved) > 0 {
				obj["resolved_tools"] = resolved
			}
		}
	}
	if rawMax, ok := obj["max_output_tokens"]; ok {
		max, ok := numberInt64(rawMax)
		if !ok || max < 1 || max > frozenMax {
			return nil, fmt.Errorf("max_output_tokens must be within 1..%d", frozenMax)
		}
	} else {
		obj["max_output_tokens"] = frozenMax
	}
	return json.Marshal(obj)
}

func numberInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case int64:
		return n, true
	case float64:
		return int64(n), n == float64(int64(n))
	case int:
		return int64(n), true
	}
	return 0, false
}

// Terminal persists one terminal run state (error, final text and measured
// usage included). Repeating the same status is duplicate=true; a different
// terminal state is rejected without overwrite. The lease/owner/Run binding is
// checked before any write.
func (c *StoreControl) Terminal(ctx context.Context, workerID string, req TerminalRequest) (TerminalResult, error) {
	fenced, _, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return TerminalResult{}, err
	}
	in := store.TerminalInput{Status: req.Status, FinalText: req.FinalText}
	if req.Error != nil {
		in.ErrorCode, in.ErrorMessage, in.ErrorRetryable = req.Error.Code, req.Error.Message, req.Error.Retryable
	}
	if req.Usage != nil {
		in.Usage = &store.TerminalUsage{InputTokens: req.Usage.InputTokens, OutputTokens: req.Usage.OutputTokens,
			CachedTokens: req.Usage.CachedTokens, CacheWriteTokens: req.Usage.CacheWriteTokens}
	}
	duplicate, err := c.store.FinishRunTerminal(ctx, fenced.UserID, req.Lease.RunID, in)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return TerminalResult{}, &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "run already has a different terminal state"}
		}
		return TerminalResult{}, controlError(err)
	}
	// Release the control Task lease so it is not held until expiry. A duplicate
	// terminal retries the release in case the first attempt failed after the
	// run state was already durable; an already-terminal Task is acceptable.
	reason := in.ErrorMessage
	if reason == "" {
		reason = req.Status
	}
	if err := c.leases.Finish(ctx, fenced, req.Status, reason); err != nil {
		if duplicate {
			if errors.Is(err, taskapi.ErrLeaseLost) || errors.Is(err, taskapi.ErrLeaseInvalid) || errors.Is(err, taskapi.ErrConflict) {
				return TerminalResult{Status: req.Status, Duplicate: duplicate}, nil
			}
		}
		return TerminalResult{}, controlError(err)
	}
	return TerminalResult{Status: req.Status, Duplicate: duplicate}, nil
}

// Events appends the validated worker events idempotently and returns the
// server-assigned latest seq.
func (c *StoreControl) Events(ctx context.Context, workerID string, req EventsRequest) (EventsResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return EventsResult{}, err
	}
	if runTerminal(run.Status) {
		return EventsResult{}, terminalLeaseError()
	}
	accepted, latest, err := c.store.AppendWorkerEvents(ctx, fenced.UserID, req.Lease.RunID, req.Events)
	if err != nil {
		if errors.Is(err, store.ErrDuplicateEvent) {
			return EventsResult{}, &FrameError{Code: agentprotocol.CodeDuplicateID, Message: "event id was already used with different content"}
		}
		if errors.Is(err, store.ErrConflict) {
			return EventsResult{}, terminalLeaseError()
		}
		return EventsResult{}, controlError(err)
	}
	return EventsResult{Accepted: accepted, LatestSeq: latest}, nil
}

// Compaction persists the checkpoint against the run's server-confirmed
// sequence. A stale checkpoint is reported as a result (never as accepted) and
// leaves the old checkpoint intact.
func (c *StoreControl) Compaction(ctx context.Context, workerID string, req CompactionRequest) (CompactionResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return CompactionResult{}, err
	}
	if runTerminal(run.Status) {
		return CompactionResult{}, terminalLeaseError()
	}
	status, checkpointID, err := c.store.SaveRunCheckpoint(ctx, fenced.UserID, req.Lease.RunID, store.CheckpointInput{
		CompactionID: req.CompactionID, Summary: req.Checkpoint.Summary,
		ReplacesThroughIndex: req.Checkpoint.ReplacesThroughIndex,
		TokensBefore:         req.Checkpoint.TokensBefore, TokensAfter: req.Checkpoint.TokensAfter,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return CompactionResult{}, terminalLeaseError()
		}
		return CompactionResult{}, controlError(err)
	}
	return CompactionResult{CompactionID: req.CompactionID, Status: status, CheckpointID: checkpointID}, nil
}

var (
	_ ModelStepService  = (*StoreControl)(nil)
	_ TerminalService   = (*StoreControl)(nil)
	_ EventsService     = (*StoreControl)(nil)
	_ CompactionService = (*StoreControl)(nil)
)
