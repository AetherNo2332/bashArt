package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/agent/surface/workerhttp"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
)

// model-step is the only user-scoped model execution port of the platform API.
// The Node worker sends a stable step id and a canonical model request; this
// handler re-checks the delegation, the live owner/target and the current
// agent.run control Task fence, then delegates to the existing real
// Task+Billing+provider model-step runner. Budget checks, canonical request
// fingerprinting, task idempotency, settlement retry and unknown-outcome
// handling remain owned by that runner and Task/Billing; this file must not
// duplicate or weaken them.

type agentWorkerModelStepControl struct {
	WorkerID string `json:"worker_id"`
	LeaseID  string `json:"lease_id"`
	Fence    int64  `json:"fence"`
}

type agentWorkerModelStepRequest struct {
	OwnerUserID     string                      `json:"owner_user_id"`
	RunID           string                      `json:"run_id"`
	StepID          string                      `json:"step_id"`
	StepIndex       int64                       `json:"step_index"`
	ModelID         string                      `json:"model_id"`
	MaxOutputTokens int64                       `json:"max_output_tokens"`
	Control         agentWorkerModelStepControl `json:"control"`
	Request         json.RawMessage             `json:"request"`
}

type agentWorkerModelStepMessage struct {
	Text      string           `json:"text"`
	ToolCalls []map[string]any `json:"tool_calls"`
}

type agentWorkerModelStepUsage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CachedTokens     int64 `json:"cached_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
}

type agentWorkerModelStepResponse struct {
	StepID           string                      `json:"step_id"`
	Status           string                      `json:"status"`
	Message          agentWorkerModelStepMessage `json:"message"`
	Usage            agentWorkerModelStepUsage   `json:"usage"`
	StopReason       string                      `json:"stop_reason"`
	CostMicrocredits int64                       `json:"cost_microcredits"`
}

func validateAgentWorkerModelStepRequest(body *agentWorkerModelStepRequest) error {
	if err := requireAgentWorkerExecutionField("owner_user_id", body.OwnerUserID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("run_id", body.RunID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("step_id", body.StepID); err != nil {
		return err
	}
	if body.StepIndex < 0 {
		return agentWorkerExecutionInvalidError("step_index must be non-negative")
	}
	if err := requireAgentWorkerExecutionField("model_id", body.ModelID); err != nil {
		return err
	}
	if body.MaxOutputTokens <= 0 {
		return agentWorkerExecutionInvalidError("max_output_tokens must be a positive integer")
	}
	if err := requireAgentWorkerExecutionField("control.worker_id", body.Control.WorkerID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("control.lease_id", body.Control.LeaseID); err != nil {
		return err
	}
	if body.Control.Fence <= 0 {
		return agentWorkerExecutionInvalidError("control.fence must be a positive integer")
	}
	trimmed := bytes.TrimSpace(body.Request)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return agentWorkerExecutionInvalidError("request is required")
	}
	return nil
}

// agentWorkerCanonicalModelStepRequest validates the canonical model request
// shape and returns key-sorted compact JSON so the Task input fingerprint is
// stable across retries. It never rewrites message content, tool names or any
// other caller field; the only edit is inserting the top-level
// max_output_tokens when the request omitted it (bounded by the body field).
// All returned errors are static strings and never echo request content.
func agentWorkerCanonicalModelStepRequest(raw json.RawMessage, maxOutputTokens int64) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("request is required")
	}
	if !json.Valid(trimmed) {
		return nil, errors.New("request must be valid JSON")
	}
	canonical, err := agentWorkerCanonicalJSON(trimmed)
	if err != nil {
		return nil, errors.New("request must be a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(canonical))
	dec.UseNumber()
	var object map[string]any
	if err := dec.Decode(&object); err != nil || object == nil {
		return nil, errors.New("request must be a JSON object")
	}
	messages, ok := object["messages"].([]any)
	if !ok || len(messages) == 0 {
		return nil, errors.New("request.messages must be a non-empty array")
	}
	for _, item := range messages {
		message, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("request.messages entries must be objects")
		}
		role, ok := message["role"].(string)
		if !ok || strings.TrimSpace(role) == "" {
			return nil, errors.New("request.messages entries require a non-empty role")
		}
		content, ok := message["content"].(string)
		if !ok || strings.TrimSpace(content) == "" {
			return nil, errors.New("request.messages entries require non-empty string content")
		}
	}
	if value, exists := object["system"]; exists {
		if _, ok := value.(string); !ok {
			return nil, errors.New("request.system must be a string")
		}
	}
	if value, exists := object["tools"]; exists {
		list, ok := value.([]any)
		if !ok {
			return nil, errors.New("request.tools must be an array of tool names")
		}
		for _, item := range list {
			if _, ok := item.(string); !ok {
				return nil, errors.New("request.tools must be an array of tool names")
			}
		}
	}
	if value, exists := object["max_output_tokens"]; exists {
		number, ok := value.(json.Number)
		if !ok {
			return nil, errors.New("request.max_output_tokens must be a positive integer")
		}
		parsed, err := number.Int64()
		if err != nil || parsed <= 0 || parsed > maxOutputTokens {
			return nil, errors.New("request.max_output_tokens must be between 1 and max_output_tokens")
		}
	} else {
		object["max_output_tokens"] = json.Number(strconv.FormatInt(maxOutputTokens, 10))
	}
	normalized, err := json.Marshal(object)
	if err != nil {
		return nil, errors.New("request cannot be encoded")
	}
	return normalized, nil
}

// agentWorkerModelStepResponseFromOutput validates the port output and builds
// the B02 §3.1 response. Stop reasons follow the old workerhttp contract.
func agentWorkerModelStepResponseFromOutput(stepID string, out workerhttp.ModelStepOutput) (agentWorkerModelStepResponse, error) {
	if out.StepID != stepID {
		return agentWorkerModelStepResponse{}, errors.New("model-step runner returned an invalid step id")
	}
	toolCalls := make([]map[string]any, 0, len(out.ToolCalls))
	toolCalls = append(toolCalls, out.ToolCalls...)
	stop := out.StopReason
	if stop == "" {
		stop = "stop"
	}
	if stop != "stop" && stop != "length" && stop != "tool_use" {
		return agentWorkerModelStepResponse{}, errors.New("model-step runner returned an unsupported stop reason")
	}
	if len(toolCalls) > 0 && stop == "stop" {
		stop = "tool_use"
	}
	return agentWorkerModelStepResponse{
		StepID: stepID, Status: "completed",
		Message: agentWorkerModelStepMessage{Text: out.Text, ToolCalls: toolCalls},
		Usage: agentWorkerModelStepUsage{
			InputTokens: out.Usage.InputTokens, OutputTokens: out.Usage.OutputTokens,
			CachedTokens: out.Usage.CachedTokens, CacheWriteTokens: out.Usage.CacheWriteTokens,
		},
		StopReason: stop, CostMicrocredits: out.CostMicrocredits,
	}, nil
}

// agentWorkerExecutionModelStepError maps the old FrameError taxonomy onto the
// B02 platform error envelope. Messages are fixed per code; raw runner or
// provider text is never copied into a response, so credentials, URLs or
// upstream bodies cannot leak through an error message.
func agentWorkerExecutionModelStepError(err error) error {
	var frameErr *workerhttp.FrameError
	if errors.As(err, &frameErr) && frameErr != nil {
		return agentWorkerExecutionModelStepFrameError(frameErr.Code)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return newAgentWorkerError(http.StatusGatewayTimeout, "timeout", "model-step execution timed out", true)
	case errors.Is(err, context.Canceled):
		return newAgentWorkerError(http.StatusConflict, "conflict", "model-step request was canceled", false)
	default:
		return newAgentWorkerError(http.StatusServiceUnavailable, "unavailable", "model-step execution is unavailable", true)
	}
}

func agentWorkerExecutionModelStepFrameError(code string) error {
	switch code {
	case agentprotocol.CodeBudgetExhausted:
		return newAgentWorkerError(http.StatusPaymentRequired, "budget_exhausted", "model-step budget is insufficient", false)
	case agentprotocol.CodeDuplicateStepMismatch, agentprotocol.CodeDuplicateID:
		return newAgentWorkerError(http.StatusConflict, "duplicate_step_mismatch", "step id was already used with a different request", false)
	case agentprotocol.CodeLeaseLost:
		return newAgentWorkerError(http.StatusConflict, "lease_lost", "model-step control lease is no longer valid", false)
	case agentprotocol.CodeForbidden, agentprotocol.CodePermissionDenied:
		return newAgentWorkerError(http.StatusForbidden, "forbidden", "model-step is not authorized", false)
	case agentprotocol.CodeInvalidValue, agentprotocol.CodeInvalidFrame, agentprotocol.CodeMissingField,
		agentprotocol.CodeInvalidType, agentprotocol.CodeUnknownField, agentprotocol.CodeInvalidErrorClass,
		agentprotocol.CodeDefinitionMismatch:
		return newAgentWorkerError(http.StatusBadRequest, "invalid", "model-step request is invalid", false)
	case agentprotocol.CodeUnavailable:
		return newAgentWorkerError(http.StatusServiceUnavailable, "unavailable", "model-step execution is unavailable", true)
	case agentprotocol.CodeRateLimited:
		return newAgentWorkerError(http.StatusServiceUnavailable, "unavailable", "model-step execution is rate limited", true)
	case agentprotocol.CodeTimeout:
		return newAgentWorkerError(http.StatusGatewayTimeout, "timeout", "model-step execution timed out", true)
	case agentprotocol.CodeStreamInterrupted:
		return newAgentWorkerError(http.StatusServiceUnavailable, "unavailable", "model-step stream was interrupted", true)
	case agentprotocol.CodeCanceled:
		return newAgentWorkerError(http.StatusConflict, "conflict", "model-step was canceled", false)
	case agentprotocol.CodeRunNotFound:
		return newAgentWorkerError(http.StatusNotFound, "not_found", "model-step run was not found", false)
	case agentprotocol.CodeUnauthenticated:
		return newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "model-step authentication failed", false)
	case agentprotocol.CodeUnsupportedVersion:
		return newAgentWorkerError(http.StatusUpgradeRequired, "contract_version_unsupported", "model-step contract version is not supported", false)
	case agentprotocol.CodeApprovalPending:
		return newAgentWorkerError(http.StatusForbidden, "approval_required", "model-step requires approval", false)
	case agentprotocol.CodeScopeNotEnabled:
		return newAgentWorkerError(http.StatusForbidden, "scope_not_enabled", "model-step scope is not enabled", false)
	case agentprotocol.CodeInternal:
		return newAgentWorkerError(http.StatusInternalServerError, "internal", "model-step execution failed", false)
	default:
		return newAgentWorkerError(http.StatusInternalServerError, "internal", "model-step execution failed", false)
	}
}

// handleModelStep is the final execution gate for one Agent model step. It
// re-checks the owner/target and the real Task fence before calling the
// backend; any denial or lost lease returns before the backend, so the
// provider is never called with an invalid control lease.
func (h *AgentWorkerExecutionHandler) handleModelStep(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r, false)
	if err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	var body agentWorkerModelStepRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxModelStepBody); err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	if err := validateAgentWorkerModelStepRequest(&body); err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	if err := agentWorkerRequireOwner(claims, body.OwnerUserID); err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	requestJSON, err := agentWorkerCanonicalModelStepRequest(body.Request, body.MaxOutputTokens)
	if err != nil {
		writeAgentWorkerError(w, agentWorkerExecutionInvalidError(err.Error()))
		return
	}
	ctx := r.Context()
	principal, err := h.requireActiveOwner(ctx, body.OwnerUserID)
	if err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	if err := h.authorizeOwnerTarget(ctx, principal, body.OwnerUserID); err != nil {
		writeAgentWorkerError(w, err)
		return
	}
	fenced, err := h.tasks.FenceClaimed(ctx, body.Control.LeaseID, body.Control.WorkerID)
	if err != nil {
		writeAgentWorkerError(w, agentWorkerExecutionLeaseError(err))
		return
	}
	if fenced.TaskID != body.Control.LeaseID || fenced.WorkerID != body.Control.WorkerID || fenced.Epoch != body.Control.Fence {
		writeAgentWorkerError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer valid"))
		return
	}
	if !agentWorkerExecutionControlLeaseValid(fenced, body.Control.WorkerID, body.OwnerUserID) {
		writeAgentWorkerError(w, agentWorkerExecutionForbiddenError("model-step control lease binding mismatch"))
		return
	}
	if fenced.CancelRequested {
		writeAgentWorkerError(w, agentWorkerExecutionLeaseLostError("model-step control lease was canceled"))
		return
	}
	snapshot, err := h.tasks.Snapshot(ctx, taskPrincipalFromIdentity(principal), body.Control.LeaseID)
	if err != nil {
		if errors.Is(err, taskapi.ErrNotFound) {
			writeAgentWorkerError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer bound to this run"))
			return
		}
		writeAgentWorkerError(w, agentWorkerExecutionUnavailableError("model-step control lease state is unavailable"))
		return
	}
	if !agentWorkerExecutionControlSnapshotValid(snapshot, body.OwnerUserID, body.RunID) {
		writeAgentWorkerError(w, agentWorkerExecutionForbiddenError("model-step control lease binding mismatch"))
		return
	}
	if snapshot.Execution.Status != "running" {
		writeAgentWorkerError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer valid"))
		return
	}
	out, err := h.modelSteps.ModelStep(ctx, workerhttp.ModelStepInput{
		WorkerID: body.Control.WorkerID, OwnerUserID: body.OwnerUserID, RunID: body.RunID,
		StepID: body.StepID, StepIndex: body.StepIndex, ModelID: body.ModelID,
		MaxOutputTokens: body.MaxOutputTokens, RequestJSON: requestJSON,
	})
	if err != nil {
		writeAgentWorkerError(w, agentWorkerExecutionModelStepError(err))
		return
	}
	response, err := agentWorkerModelStepResponseFromOutput(body.StepID, out)
	if err != nil {
		writeAgentWorkerError(w, newAgentWorkerError(http.StatusInternalServerError, "internal", "model-step runner returned an invalid result", false))
		return
	}
	agentWorkerWriteJSON(w, http.StatusOK, response)
}
