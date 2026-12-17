package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/agent/surface/workerhttp"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/channeladmin"
	"bashart/backend/capability/identity"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
)

const (
	agentModelStepLeaseTTL    = 10 * time.Minute
	agentModelStepExecTimeout = 5 * time.Minute
	agentModelStepPoll        = 100 * time.Millisecond
)

// agentModelStepRunner is the real Go model port: it uses the existing Task
// intake (which quotes and reserves through Billing), claims the standard
// agent.model_step task through Task's fenced execution API, calls the
// configured text provider adapter with the channel's server-side credentials,
// settles measured usage through Task.CompleteClaimed, and returns the settled
// step result. The TS worker never holds upstream credentials.
type agentModelStepRunner struct {
	tasks       *task.Module
	provider    *provider.Module
	protocol    *protocol.Module
	channels    *channeladmin.Module
	identity    *identity.Module
	leaseTTL    time.Duration
	execTimeout time.Duration
	pollEvery   time.Duration
}

func newAgentModelStepRunner(w *Workbench) (*agentModelStepRunner, error) {
	if w == nil || w.Task == nil || w.Provider == nil || w.Protocol == nil || w.ChannelAdmin == nil ||
		w.Slice1 == nil || w.Slice1.Identity == nil {
		return nil, errors.New("assembly: agent model-step runner requires Task, Identity, Provider, Protocol and ChannelAdmin")
	}
	return &agentModelStepRunner{
		tasks: w.Task, provider: w.Provider, protocol: w.Protocol,
		channels: w.ChannelAdmin, identity: w.Slice1.Identity,
		leaseTTL: agentModelStepLeaseTTL, execTimeout: agentModelStepExecTimeout, pollEvery: agentModelStepPoll,
	}, nil
}

// NewAgentModelStepRunner builds the real Go model-step port over an assembled
// Workbench. It is the narrow entry used by tests and other composition roots.
func NewAgentModelStepRunner(w *Workbench) (workerhttp.ModelStepRunner, error) {
	return newAgentModelStepRunner(w)
}

var _ workerhttp.ModelStepRunner = (*agentModelStepRunner)(nil)

type storedModelStepResult struct {
	StepID     string           `json:"step_id"`
	Text       string           `json:"text"`
	Reasoning  string           `json:"reasoning,omitempty"`
	StopReason string           `json:"stop_reason"`
	ToolCalls  []map[string]any `json:"tool_calls,omitempty"`
	Usage      struct {
		InputTokens      int64 `json:"input_tokens"`
		OutputTokens     int64 `json:"output_tokens"`
		CachedTokens     int64 `json:"cached_tokens,omitempty"`
		CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
	} `json:"usage"`
}

// ModelStep is idempotent on (owner, run id, step id). Task intake derives the
// quote/reserve and the idempotency fingerprint from the same canonical
// request; a replay returns the same Task/order, a changed request for the same
// step id is ErrFingerprintMismatch, and insufficient budget fails before any
// claim or provider call.
func (r *agentModelStepRunner) ModelStep(ctx context.Context, in workerhttp.ModelStepInput) (workerhttp.ModelStepOutput, error) {
	if r == nil || r.tasks == nil || r.identity == nil {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "model-step runner is not wired"}
	}
	// The upstream call and its settlement must survive a disconnected worker
	// request: the same step id replays the durable Task result afterwards.
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.execTimeout)
	defer cancel()
	principal, err := r.identity.TaskPrincipal(execCtx, in.OwnerUserID)
	if err != nil || principal.UserID != in.OwnerUserID || principal.Status != "active" {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeForbidden, Message: "model-step owner is not active"}
	}
	taskPrincipal := taskPrincipalFromIdentity(principal)
	handle, err := r.tasks.SubmitForPrincipal(execCtx, taskPrincipal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: in.OwnerUserID}, ConsumerKind: "agent",
		BusinessRef: in.RunID, OperationID: in.StepID,
		IdempotencyKey: "agent.model_step:" + in.RunID + ":" + in.StepID,
		Intent: taskapi.Intent{
			Capability: "agent.model_step", Model: in.ModelID, Operation: "model_step",
			Options: map[string]any{"request": json.RawMessage(in.RequestJSON), "step_index": in.StepIndex},
		},
	})
	if err != nil {
		return workerhttp.ModelStepOutput{}, modelStepSubmitError(err)
	}
	if strings.TrimSpace(handle.TaskID) == "" {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "model-step task intake returned no task id"}
	}
	workerID := "agent-model:" + in.WorkerID
	for {
		if err := execCtx.Err(); err != nil {
			return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeTimeout, Message: "model-step timed out waiting for settlement"}
		}
		snap, err := r.tasks.Snapshot(execCtx, taskPrincipal, handle.TaskID)
		if err != nil {
			return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "model-step task state is unavailable"}
		}
		switch snap.Execution.Status {
		case "succeeded":
			return modelStepOutputFromTask(snap, in.StepID)
		case "failed", "canceled":
			return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "model-step task ended without a completed result"}
		}
		claim, claimErr := r.tasks.ClaimScoped(execCtx, "agent", "agent.model_step", "agent_model_step", workerID, r.leaseTTL)
		if claimErr == nil {
			if err := r.executeClaimedModelStep(execCtx, claim); err != nil {
				return workerhttp.ModelStepOutput{}, modelStepRuntimeError(err)
			}
			continue
		}
		if !errors.Is(claimErr, taskapi.ErrNoTask) {
			return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "model-step task claim is unavailable"}
		}
		select {
		case <-execCtx.Done():
			return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeTimeout, Message: "model-step timed out waiting for settlement"}
		case <-time.After(r.pollEvery):
		}
	}
}

func modelStepSubmitError(err error) error {
	switch {
	case errors.Is(err, billingapi.ErrInsufficientCredits), errors.Is(err, taskapi.ErrChargeLimitExceeded):
		return &workerhttp.FrameError{Code: agentprotocol.CodeBudgetExhausted, Message: "model-step budget is insufficient"}
	case errors.Is(err, taskapi.ErrFingerprintMismatch):
		return &workerhttp.FrameError{Code: agentprotocol.CodeDuplicateStepMismatch, Message: "step id was already used with a different request"}
	case errors.Is(err, taskapi.ErrDenied):
		return &workerhttp.FrameError{Code: agentprotocol.CodeForbidden, Message: "model-step target is not authorized"}
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, billingapi.ErrInvalidRequest):
		return &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model-step request cannot be quoted for the frozen model"}
	}
	return err
}

func modelStepRuntimeError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrLeaseLost), errors.Is(err, taskapi.ErrLeaseInvalid):
		return &workerhttp.FrameError{Code: agentprotocol.CodeLeaseLost, Message: "model-step task lease was lost"}
	case errors.Is(err, context.DeadlineExceeded):
		return &workerhttp.FrameError{Code: agentprotocol.CodeTimeout, Message: "model-step execution timed out"}
	default:
		return &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "model-step execution could not be completed or reconciled"}
	}
}

func modelStepOutputFromTask(snap taskapi.TaskSnapshot, stepID string) (workerhttp.ModelStepOutput, error) {
	var stored storedModelStepResult
	if err := json.Unmarshal(snap.Result, &stored); err != nil || stored.StepID != stepID {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "settled model-step result is missing or malformed"}
	}
	stop := stored.StopReason
	if stop == "" {
		if len(stored.ToolCalls) > 0 {
			stop = "tool_use"
		} else {
			stop = "stop"
		}
	}
	return workerhttp.ModelStepOutput{
		StepID: stepID, Text: stored.Text, StopReason: stop, ToolCalls: stored.ToolCalls,
		Usage: workerhttp.ModelUsage{
			InputTokens: stored.Usage.InputTokens, OutputTokens: stored.Usage.OutputTokens,
			CachedTokens: stored.Usage.CachedTokens, CacheWriteTokens: stored.Usage.CacheWriteTokens,
		},
		CostMicrocredits: snap.Billing.Charged,
	}, nil
}

type modelStepInputSnapshot struct {
	RunID     string          `json:"run_id"`
	StepID    string          `json:"step_id"`
	StepIndex *int64          `json:"step_index,omitempty"`
	Request   json.RawMessage `json:"request"`
}

type modelStepRequestObject struct {
	System   string `json:"system"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Tools           []string `json:"tools"`
	MaxOutputTokens int64    `json:"max_output_tokens"`
}

type modelStepPlanObject struct {
	Capability      string `json:"capability"`
	Operation       string `json:"operation"`
	Model           string `json:"model"`
	Protocol        string `json:"protocol"`
	MaxOutputTokens int64  `json:"max_output_tokens"`
}

// executeClaimedModelStep executes whatever agent.model_step Task the fenced
// claim returned. It never invents a success: provider/protocol failure marks
// the task failed through Task, and only a real provider text response with
// measured usage is completed and settled.
func (r *agentModelStepRunner) executeClaimedModelStep(ctx context.Context, claim taskapi.Claim) error {
	lease, err := r.tasks.FenceClaimed(ctx, claim.Task.TaskID, claim.Lease.WorkerID)
	if err != nil {
		return err
	}
	lease, err = r.tasks.RenewClaimed(ctx, lease, r.leaseTTL)
	if err != nil {
		return err
	}
	if lease.CancelRequested {
		return r.tasks.FailClaimed(ctx, lease, "canceled", "canceled by owner")
	}
	if claim.Task.Capability != "agent.model_step" || claim.Task.TaskType != "agent_model_step" {
		return r.tasks.FailClaimed(ctx, lease, "failed", "claim is not an agent.model_step task")
	}
	var input modelStepInputSnapshot
	var request modelStepRequestObject
	var plan modelStepPlanObject
	if err := json.Unmarshal([]byte(claim.Task.InputJSON), &input); err != nil ||
		json.Unmarshal(input.Request, &request) != nil ||
		json.Unmarshal([]byte(claim.Task.PlanJSON), &plan) != nil {
		return r.tasks.FailClaimed(ctx, lease, "failed", "frozen model-step input or plan is malformed")
	}
	if plan.Capability != "agent.model_step" || strings.TrimSpace(plan.Protocol) == "" || strings.TrimSpace(plan.Model) == "" ||
		len(request.Messages) == 0 || request.MaxOutputTokens < 1 {
		return r.tasks.FailClaimed(ctx, lease, "failed", "frozen model-step plan is incomplete")
	}
	adapter, ok := r.protocol.Resolve(plan.Protocol)
	if !ok {
		return r.tasks.FailClaimed(ctx, lease, "failed", "provider protocol adapter is unavailable")
	}
	credentials, err := r.channels.Credentials(ctx, claim.Task.ChannelID)
	if err != nil || strings.TrimSpace(credentials.BaseURL) == "" {
		return r.tasks.FailClaimed(ctx, lease, "failed", "provider channel credentials are unavailable")
	}
	extraHeaders := map[string]string{}
	if strings.TrimSpace(credentials.APIKey) != "" {
		extraHeaders["Authorization"] = "Bearer " + strings.TrimSpace(credentials.APIKey)
	}
	for _, message := range request.Messages {
		if strings.TrimSpace(message.Role) == "" || strings.TrimSpace(message.Content) == "" {
			return r.tasks.FailClaimed(ctx, lease, "failed", "model-step message is incomplete")
		}
	}
	var (
		text, reasoning string
		toolCalls       []map[string]any
		rawUsage        map[string]any
	)
	if agentAdapter, ok := adapter.(protocolapi.AgentAdapter); ok {
		var requestMap map[string]any
		if err := json.Unmarshal(input.Request, &requestMap); err != nil || requestMap == nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "frozen model-step request is malformed")
		}
		agentSpec, err := agentAdapter.BuildAgent(ctx, protocolapi.AgentRequestContext{
			BaseURL: credentials.BaseURL, Model: plan.Model, Request: requestMap,
		})
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider agent request is unsupported")
		}
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, agentSpec, extraHeaders)
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider model request failed")
		}
		parsed, err := agentAdapter.ParseAgent(ctx, wire.Body)
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider model response was invalid")
		}
		text, reasoning, toolCalls, rawUsage = parsed.Text, parsed.Reasoning, parsed.ToolCalls, parsed.Usage
	} else {
		genRequest := protocolapi.GenerationRequest{
			Capability: protocolapi.Capability("text"), Model: plan.Model, Operation: "text",
			Instructions: request.System, Extra: map[string]any{"max_tokens": request.MaxOutputTokens},
		}
		for _, message := range request.Messages {
			genRequest.Messages = append(genRequest.Messages, protocolapi.Message{Role: message.Role, Content: message.Content})
		}
		createSpec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{BaseURL: credentials.BaseURL, Request: genRequest})
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider create request is unsupported")
		}
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, createSpec, extraHeaders)
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider model request failed")
		}
		created, err := parseCreate(ctx, adapter, genRequest, wire.Body)
		if err != nil {
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider model response was invalid")
		}
		status := strings.ToLower(strings.TrimSpace(string(created.Status)))
		switch status {
		case "failed", "cancelled", "canceled":
			return r.tasks.FailClaimed(ctx, lease, "failed", "provider reported the model step as failed")
		case "succeeded":
		default:
			return r.tasks.FailClaimed(ctx, lease, "failed", "text provider returned an unsupported asynchronous status")
		}
		if created.Result == nil {
			return r.tasks.FailClaimedWithEvidence(ctx, lease, taskapi.Completion{
				Status: "failed", Error: "provider returned success without a text result", ProviderSucceeded: true,
			})
		}
		text, reasoning, rawUsage = created.Result.Text, created.Result.Reasoning, created.Result.Usage
	}
	usage := providerUsage(rawUsage, request, plan.Model)
	var stored storedModelStepResult
	stored.StepID = input.StepID
	stored.Text = text
	stored.Reasoning = reasoning
	stored.StopReason = "stop"
	if len(toolCalls) > 0 {
		stored.ToolCalls = toolCalls
		stored.StopReason = "tool_use"
	}
	stored.Usage.InputTokens = usage.InputTokens
	stored.Usage.OutputTokens = usage.OutputTokens
	stored.Usage.CachedTokens = usage.CachedTokens
	stored.Usage.CacheWriteTokens = usage.CacheWriteTokens
	body, err := json.Marshal(stored)
	if err != nil {
		return r.tasks.FailClaimedWithEvidence(ctx, lease, taskapi.Completion{
			Status: "failed", Error: "model-step result could not be persisted", ProviderSucceeded: true, ResultPersistenceFailed: true,
		})
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		lastErr = r.tasks.CompleteClaimed(ctx, lease, taskapi.Completion{
			Status: "succeeded", ResultJSON: string(body), Usage: usage,
		})
		if lastErr == nil {
			return nil
		}
		// CompleteClaimed already converges an order that Billing settled
		// before a lost task write; a small retry also resolves a transient
		// state write while the same fenced lease is still live.
		select {
		case <-ctx.Done():
			return lastErr
		case <-time.After(25 * time.Millisecond):
		}
	}
	return lastErr
}

// providerUsage converts the provider-neutral usage map into Task's four token
// counters. InputTokens includes cached and cache-write tokens (Billing
// subtracts them before pricing), matching the existing pricing contract. When
// a text provider omitted usage entirely, settle conservatively at the quoted
// prompt/output estimate instead of silently charging zero.
func providerUsage(raw map[string]any, request modelStepRequestObject, _ string) taskapi.Usage {
	usage := taskapi.Usage{}
	if raw != nil {
		usage.InputTokens = firstInt(raw, "input_tokens", "prompt_tokens")
		usage.OutputTokens = firstInt(raw, "output_tokens", "completion_tokens")
		usage.CachedTokens = firstInt(raw, "cached_tokens")
		usage.CacheWriteTokens = firstInt(raw, "cache_write_tokens")
		// Anthropic-style cache counters are separate from input_tokens.
		if cacheRead := firstInt(raw, "cache_read_input_tokens"); cacheRead > 0 {
			usage.CachedTokens += cacheRead
			usage.InputTokens += cacheRead
		}
		if cacheWrite := firstInt(raw, "cache_creation_input_tokens"); cacheWrite > 0 {
			usage.CacheWriteTokens += cacheWrite
			usage.InputTokens += cacheWrite
		}
		if usage.CachedTokens == 0 {
			usage.CachedTokens = nestedCachedTokens(raw)
		}
	}
	if usage.InputTokens > 0 || usage.OutputTokens > 0 {
		return usage
	}
	total := request.System
	for _, message := range request.Messages {
		total += "\n" + message.Content
	}
	usage.InputTokens = int64((utf8.RuneCountInString(total) + 3) / 4)
	usage.OutputTokens = request.MaxOutputTokens
	return usage
}

func firstInt(raw map[string]any, keys ...string) int64 {
	for _, key := range keys {
		if value, ok := raw[key]; ok {
			if n, ok := numericJSONInt(value); ok {
				return n
			}
		}
	}
	return 0
}

func numericJSONInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), typed == float64(int64(typed))
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case json.Number:
		n, err := typed.Int64()
		return n, err == nil
	}
	return 0, false
}

func nestedCachedTokens(raw map[string]any) int64 {
	for _, outer := range []string{"prompt_tokens_details", "input_tokens_details"} {
		if details, ok := raw[outer].(map[string]any); ok {
			if n, ok := numericJSONInt(details["cached_tokens"]); ok {
				return n
			}
		}
	}
	return 0
}
