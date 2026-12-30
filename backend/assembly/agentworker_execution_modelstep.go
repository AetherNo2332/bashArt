package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/agentgateway"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	taskapi "bashart/backend/capability/task/api"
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

// agentWorkerModelStepUsage is the usage JSON of one model-step response. It
// mirrors agentWorkerModelUsage: input_tokens and output_tokens are always
// present, while cached_tokens / cache_write_tokens are omitted when the
// provider did not report them (nil) and serialized as 0 for an explicit zero
// reading (omitempty drops only nil pointers, never a pointer to 0).
type agentWorkerModelStepUsage struct {
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CachedTokens     *int64 `json:"cached_tokens,omitempty"`
	CacheWriteTokens *int64 `json:"cache_write_tokens,omitempty"`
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
func agentWorkerModelStepResponseFromOutput(stepID string, out agentWorkerModelStepOutput) (agentWorkerModelStepResponse, error) {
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
	var frameErr *agentWorkerModelStepError
	if errors.As(err, &frameErr) && frameErr != nil {
		return agentWorkerExecutionModelStepFrameError(frameErr.Code)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return agentgatewayhttp.NewPlatformError(http.StatusGatewayTimeout, "timeout", "model-step execution timed out", true)
	case errors.Is(err, context.Canceled):
		return agentgatewayhttp.NewPlatformError(http.StatusConflict, "conflict", "model-step request was canceled", false)
	default:
		return agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "model-step execution is unavailable", true)
	}
}

func agentWorkerExecutionModelStepFrameError(code string) error {
	switch code {
	case agentWorkerCodeBudgetExhausted:
		return agentgatewayhttp.NewPlatformError(http.StatusPaymentRequired, "budget_exhausted", "model-step budget is insufficient", false)
	case agentWorkerCodeDuplicateStepMismatch, agentWorkerCodeDuplicateID:
		return agentgatewayhttp.NewPlatformError(http.StatusConflict, "duplicate_step_mismatch", "step id was already used with a different request", false)
	case agentWorkerCodeLeaseLost:
		return agentgatewayhttp.NewPlatformError(http.StatusConflict, "lease_lost", "model-step control lease is no longer valid", false)
	case agentWorkerCodeForbidden, agentWorkerCodePermissionDenied:
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "forbidden", "model-step is not authorized", false)
	case agentWorkerCodeInvalidValue, agentWorkerCodeInvalidFrame, agentWorkerCodeMissingField,
		agentWorkerCodeInvalidType, agentWorkerCodeUnknownField, agentWorkerCodeInvalidErrorClass,
		agentWorkerCodeDefinitionMismatch:
		return agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "model-step request is invalid", false)
	case agentWorkerCodeUnavailable:
		return agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "model-step execution is unavailable", true)
	case agentWorkerCodeRateLimited:
		return agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "model-step execution is rate limited", true)
	case agentWorkerCodeTimeout:
		return agentgatewayhttp.NewPlatformError(http.StatusGatewayTimeout, "timeout", "model-step execution timed out", true)
	case agentWorkerCodeStreamInterrupted:
		return agentgatewayhttp.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "model-step stream was interrupted", true)
	case agentWorkerCodeCanceled:
		return agentgatewayhttp.NewPlatformError(http.StatusConflict, "conflict", "model-step was canceled", false)
	case agentWorkerCodeRunNotFound:
		return agentgatewayhttp.NewPlatformError(http.StatusNotFound, "not_found", "model-step run was not found", false)
	case agentWorkerCodeUnauthenticated:
		return agentgatewayhttp.NewPlatformError(http.StatusUnauthorized, "unauthorized", "model-step authentication failed", false)
	case agentWorkerCodeUnsupportedVersion:
		return agentgatewayhttp.NewPlatformError(http.StatusUpgradeRequired, "contract_version_unsupported", "model-step contract version is not supported", false)
	case agentWorkerCodeApprovalPending:
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "approval_required", "model-step requires approval", false)
	case agentWorkerCodeScopeNotEnabled:
		return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "scope_not_enabled", "model-step scope is not enabled", false)
	case agentWorkerCodeInternal:
		return agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "model-step execution failed", false)
	default:
		return agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "model-step execution failed", false)
	}
}

// handleModelStep is the final execution gate for one Agent model step. It
// re-checks the owner/target and the real Task fence before calling the
// backend; any denial or lost lease returns before the backend, so the
// provider is never called with an invalid control lease.
func (h *AgentWorkerExecutionHandler) handleModelStep(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r, false)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var body agentWorkerModelStepRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxModelStepBody); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := validateAgentWorkerModelStepRequest(&body); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, body.OwnerUserID); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	requestJSON, err := agentWorkerCanonicalModelStepRequest(body.Request, body.MaxOutputTokens)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionInvalidError(err.Error()))
		return
	}
	ctx := r.Context()
	principal, err := h.requireActiveOwner(ctx, body.OwnerUserID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := h.authorizeOwnerTarget(ctx, principal, body.OwnerUserID); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	fenced, err := h.tasks.FenceClaimed(ctx, body.Control.LeaseID, body.Control.WorkerID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseError(err))
		return
	}
	if fenced.TaskID != body.Control.LeaseID || fenced.WorkerID != body.Control.WorkerID || fenced.Epoch != body.Control.Fence {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer valid"))
		return
	}
	if !agentWorkerExecutionControlLeaseValid(fenced, body.Control.WorkerID, body.OwnerUserID) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("model-step control lease binding mismatch"))
		return
	}
	if fenced.CancelRequested {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("model-step control lease was canceled"))
		return
	}
	snapshot, err := h.tasks.Snapshot(ctx, taskPrincipalFromIdentity(principal), body.Control.LeaseID)
	if err != nil {
		if errors.Is(err, taskapi.ErrNotFound) {
			agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer bound to this run"))
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionUnavailableError("model-step control lease state is unavailable"))
		return
	}
	if !agentWorkerExecutionControlSnapshotValid(snapshot, body.OwnerUserID, body.RunID) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("model-step control lease binding mismatch"))
		return
	}
	if snapshot.Execution.Status != "running" {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("model-step control lease is no longer valid"))
		return
	}
	out, err := h.modelSteps.ModelStep(ctx, agentWorkerModelStepInput{
		WorkerID: body.Control.WorkerID, OwnerUserID: body.OwnerUserID, RunID: body.RunID,
		StepID: body.StepID, StepIndex: body.StepIndex, ModelID: body.ModelID,
		MaxOutputTokens: body.MaxOutputTokens, RequestJSON: requestJSON,
	})
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionModelStepError(err))
		return
	}
	response, err := agentWorkerModelStepResponseFromOutput(body.StepID, out)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "model-step runner returned an invalid result", false))
		return
	}
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, response)
}
