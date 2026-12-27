package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/assets"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/channeladmin"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider"
	textadapter "bashart/backend/capability/provider/text"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/foundation/toolcatalog"
)

const (
	agentModelStepLeaseTTL    = 10 * time.Minute
	agentModelStepExecTimeout = 5 * time.Minute
	agentModelStepPoll        = 100 * time.Millisecond

	// agentModelStepFailureTimeout bounds the detached write that records a
	// terminal failure after the executor deadline has already expired. Without
	// it a timed-out transport error could leave the task running and
	// re-claimable, letting another worker call a provider that may already
	// have executed.
	agentModelStepFailureTimeout = 10 * time.Second
	// agentModelStepCompletionAttempts bounds the CompleteClaimed retry loop. A
	// failure after Billing settled is safe to retry: CompleteClaimed converges
	// an already-settled order to the same task result without settling again.
	agentModelStepCompletionAttempts = 3
	agentModelStepRetryDelay         = 25 * time.Millisecond

	// canonicalModelContentMarker mirrors agent/src/worker/content.ts and
	// provider/text/internal/agent.go. It is only used to fail closed when a
	// non-agent text adapter would otherwise receive a canonical envelope as
	// literal prompt text.
	canonicalModelContentMarker = "\u0001bashart/content/v1\u0001"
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
	assets      *assets.Module
	catalog     *toolcatalog.T
	leaseTTL    time.Duration
	execTimeout time.Duration
	pollEvery   time.Duration

	// completeClaimed is a test seam for injecting a transient Task terminal
	// write failure after Billing settled. Nil uses the real Task module.
	completeClaimed func(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error
}

func newAgentModelStepRunner(w *Workbench) (*agentModelStepRunner, error) {
	return newAgentModelStepRunnerWithCatalog(w, nil)
}

func newAgentModelStepRunnerWithCatalog(w *Workbench, catalog *toolcatalog.T) (*agentModelStepRunner, error) {
	if w == nil || w.Task == nil || w.Provider == nil || w.Protocol == nil || w.ChannelAdmin == nil ||
		w.Slice1 == nil || w.Slice1.Identity == nil || w.Slice1.Assets == nil {
		return nil, errors.New("assembly: agent model-step runner requires Task, Identity, Assets, Provider, Protocol and ChannelAdmin")
	}
	return &agentModelStepRunner{
		tasks: w.Task, provider: w.Provider, protocol: w.Protocol,
		channels: w.ChannelAdmin, identity: w.Slice1.Identity, assets: w.Slice1.Assets,
		catalog:  catalog,
		leaseTTL: agentModelStepLeaseTTL, execTimeout: agentModelStepExecTimeout, pollEvery: agentModelStepPoll,
	}, nil
}

// resolveModelStepTools projects frozen model-step tool names onto the live
// tool catalog schemas expected by provider/text/internal/agent.go
// (`resolved_tools`). Any requested tool missing from the catalog fails closed
// so a model never receives a fabricated or truncated schema.
func resolveModelStepTools(catalog *toolcatalog.T, names []string) ([]map[string]any, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if catalog == nil {
		return nil, errors.New("model-step tool catalog is not wired")
	}
	specs := catalog.Catalog()
	byName := make(map[string]toolapi.Spec, len(specs))
	for _, spec := range specs {
		byName[string(spec.Name)] = spec
	}
	out := make([]map[string]any, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		spec, ok := byName[name]
		if !ok {
			return nil, errors.New("model-step requested unknown tool: " + name)
		}
		seen[name] = true
		entry := map[string]any{"name": name}
		if spec.Description != "" {
			entry["description"] = spec.Description
		}
		if schema := spec.InputSchema; len(schema) > 0 {
			entry["input_schema"] = json.RawMessage(schema)
		}
		out = append(out, entry)
	}
	return out, nil
}

// NewAgentModelStepRunner builds the real Go model-step port over an assembled
// Workbench. It is the narrow entry used by tests and other composition roots.
func NewAgentModelStepRunner(w *Workbench) (agentWorkerModelStepRunner, error) {
	return newAgentModelStepRunner(w)
}

var _ agentWorkerModelStepRunner = (*agentModelStepRunner)(nil)

// storedModelStepResult is the durable Task result of one model step. It is
// intentionally limited to the frozen B02 model-step result contract: the Node
// worker's ModelStepResult frame and PlatformModelStepResponse carry only text
// and tool calls (reasoning blocks are dropped when frozen requests are built;
// see agent/src/worker/model.ts), and agentWorkerModelStepResponse has no
// reasoning field. Provider reasoning is therefore not persisted or returned
// here: storing it would be a dead write no consumer can read. Passing reasoning
// through requires adding it to the frozen contract on both sides first. Usage
// shares agentWorkerModelUsage: input_tokens / output_tokens are always present
// while cached_tokens / cache_write_tokens keep the provider's field presence
// (nil omitted, a pointer to 0 is an explicit zero, a positive pointer is a
// reported reading).
type storedModelStepResult struct {
	StepID     string                `json:"step_id"`
	Text       string                `json:"text"`
	StopReason string                `json:"stop_reason"`
	ToolCalls  []map[string]any      `json:"tool_calls,omitempty"`
	Usage      agentWorkerModelUsage `json:"usage"`
}

// ModelStep is idempotent on (owner, run id, step id). Task intake derives the
// quote/reserve and the idempotency fingerprint from the same canonical
// request; a replay returns the same Task/order, a changed request for the same
// step id is ErrFingerprintMismatch, and insufficient budget fails before any
// claim or provider call.
func (r *agentModelStepRunner) ModelStep(ctx context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
	if r == nil || r.tasks == nil || r.identity == nil {
		return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "model-step runner is not wired"}
	}
	// The upstream call and its settlement must survive a disconnected worker
	// request: the same step id replays the durable Task result afterwards.
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.execTimeout)
	defer cancel()
	principal, err := r.identity.TaskPrincipal(execCtx, in.OwnerUserID)
	if err != nil || principal.UserID != in.OwnerUserID || principal.Status != "active" {
		return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeForbidden, Message: "model-step owner is not active"}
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
		return agentWorkerModelStepOutput{}, modelStepSubmitError(err)
	}
	if strings.TrimSpace(handle.TaskID) == "" {
		return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "model-step task intake returned no task id"}
	}
	workerID := "agent-model:" + in.WorkerID
	for {
		if err := execCtx.Err(); err != nil {
			return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeTimeout, Message: "model-step timed out waiting for settlement"}
		}
		snap, err := r.tasks.Snapshot(execCtx, taskPrincipal, handle.TaskID)
		if err != nil {
			return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeUnavailable, Message: "model-step task state is unavailable"}
		}
		switch snap.Execution.Status {
		case "succeeded":
			return modelStepOutputFromTask(snap, in.StepID)
		case "failed", "canceled":
			return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "model-step task ended without a completed result"}
		}
		claim, claimErr := r.tasks.ClaimScoped(execCtx, "agent", "agent.model_step", "agent_model_step", workerID, r.leaseTTL)
		if claimErr == nil {
			if err := r.executeClaimedModelStep(execCtx, taskPrincipal, claim); err != nil {
				if claim.Task.UserID != taskPrincipal.UserID {
					continue
				}
				return agentWorkerModelStepOutput{}, modelStepRuntimeError(err)
			}
			continue
		}
		if !errors.Is(claimErr, taskapi.ErrNoTask) {
			return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeUnavailable, Message: "model-step task claim is unavailable"}
		}
		select {
		case <-execCtx.Done():
			return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeTimeout, Message: "model-step timed out waiting for settlement"}
		case <-time.After(r.pollEvery):
		}
	}
}

func resolveClaimOwnerPrincipal(
	ctx context.Context,
	caller taskapi.Principal,
	claimedUserID string,
	lookup func(context.Context, string) (identityapi.Principal, error),
) (taskapi.Principal, error) {
	if strings.TrimSpace(claimedUserID) == "" {
		return taskapi.Principal{}, errors.New("claimed model-step task has no owner user id")
	}
	if claimedUserID == caller.UserID {
		return caller, nil
	}
	if lookup == nil {
		return taskapi.Principal{}, errors.New("claimed model-step owner lookup is unavailable")
	}
	owner, err := lookup(ctx, claimedUserID)
	if err != nil || owner.UserID != claimedUserID {
		return taskapi.Principal{}, errors.New("claimed model-step task owner is unavailable")
	}
	return taskPrincipalFromIdentity(owner), nil
}

func modelStepSubmitError(err error) error {
	switch {
	case errors.Is(err, billingapi.ErrInsufficientCredits), errors.Is(err, taskapi.ErrChargeLimitExceeded):
		return &agentWorkerModelStepError{Code: agentWorkerCodeBudgetExhausted, Message: "model-step budget is insufficient"}
	case errors.Is(err, taskapi.ErrFingerprintMismatch):
		return &agentWorkerModelStepError{Code: agentWorkerCodeDuplicateStepMismatch, Message: "step id was already used with a different request"}
	case errors.Is(err, taskapi.ErrDenied):
		return &agentWorkerModelStepError{Code: agentWorkerCodeForbidden, Message: "model-step target is not authorized"}
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, billingapi.ErrInvalidRequest):
		return &agentWorkerModelStepError{Code: agentWorkerCodeInvalidValue, Message: "model-step request cannot be quoted for the frozen model"}
	}
	return err
}

func modelStepRuntimeError(err error) error {
	var frameErr *agentWorkerModelStepError
	if errors.As(err, &frameErr) {
		return frameErr
	}
	switch {
	case errors.Is(err, taskapi.ErrLeaseLost), errors.Is(err, taskapi.ErrLeaseInvalid):
		return &agentWorkerModelStepError{Code: agentWorkerCodeLeaseLost, Message: "model-step task lease was lost"}
	case errors.Is(err, context.DeadlineExceeded):
		return &agentWorkerModelStepError{Code: agentWorkerCodeTimeout, Message: "model-step execution timed out"}
	default:
		return &agentWorkerModelStepError{Code: agentWorkerCodeUnavailable, Message: "model-step execution could not be completed or reconciled"}
	}
}

func modelStepOutputFromTask(snap taskapi.TaskSnapshot, stepID string) (agentWorkerModelStepOutput, error) {
	var stored storedModelStepResult
	if err := json.Unmarshal(snap.Result, &stored); err != nil || stored.StepID != stepID {
		return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "settled model-step result is missing or malformed"}
	}
	stop := stored.StopReason
	if stop == "" {
		if len(stored.ToolCalls) > 0 {
			stop = "tool_use"
		} else {
			stop = "stop"
		}
	}
	return agentWorkerModelStepOutput{
		StepID: stepID, Text: stored.Text, StopReason: stop, ToolCalls: stored.ToolCalls,
		Usage:            stored.Usage,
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
	Reasoning       string   `json:"reasoning"`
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
func (r *agentModelStepRunner) executeClaimedModelStep(ctx context.Context, principal taskapi.Principal, claim taskapi.Claim) error {
	lease, err := r.tasks.FenceClaimed(ctx, claim.Task.TaskID, claim.Lease.WorkerID)
	if err != nil {
		return err
	}
	lease, err = r.tasks.RenewClaimed(ctx, lease, r.leaseTTL)
	if err != nil {
		return err
	}
	if lease.CancelRequested {
		if err := r.failModelStep(ctx, lease, "canceled", "canceled by owner"); err != nil {
			return err
		}
		return &agentWorkerModelStepError{Code: agentWorkerCodeCanceled, Message: "model-step was canceled by the owner"}
	}
	if claim.Task.Capability != "agent.model_step" || claim.Task.TaskType != "agent_model_step" {
		return r.failMalformedModelStep(ctx, lease, "claim is not an agent.model_step task")
	}
	var input modelStepInputSnapshot
	var request modelStepRequestObject
	var plan modelStepPlanObject
	if err := json.Unmarshal([]byte(claim.Task.InputJSON), &input); err != nil ||
		json.Unmarshal(input.Request, &request) != nil ||
		json.Unmarshal([]byte(claim.Task.PlanJSON), &plan) != nil {
		return r.failMalformedModelStep(ctx, lease, "frozen model-step input or plan is malformed")
	}
	if plan.Capability != "agent.model_step" || strings.TrimSpace(plan.Protocol) == "" || strings.TrimSpace(plan.Model) == "" ||
		len(request.Messages) == 0 || request.MaxOutputTokens < 1 {
		return r.failMalformedModelStep(ctx, lease, "frozen model-step plan is incomplete")
	}
	if !agentModelStepReasoningCanonical(request.Reasoning) {
		return r.failMalformedModelStep(ctx, lease, "frozen model-step reasoning level is invalid")
	}
	adapter, ok := r.protocol.Resolve(plan.Protocol)
	if !ok {
		return r.failMalformedModelStep(ctx, lease, "provider protocol adapter is unavailable")
	}
	credentials, err := r.channels.Credentials(ctx, claim.Task.ChannelID)
	if err != nil || strings.TrimSpace(credentials.BaseURL) == "" {
		return r.failMalformedModelStep(ctx, lease, "provider channel credentials are unavailable")
	}
	extraHeaders := map[string]string{}
	if strings.TrimSpace(credentials.APIKey) != "" {
		extraHeaders["Authorization"] = "Bearer " + strings.TrimSpace(credentials.APIKey)
	}
	for _, message := range request.Messages {
		if strings.TrimSpace(message.Role) == "" || strings.TrimSpace(message.Content) == "" {
			return r.failMalformedModelStep(ctx, lease, "model-step message is incomplete")
		}
	}

	// ClaimScoped returns any queued agent.model_step task across users, so
	// concurrent callers may legitimately execute another owner's step. Use the
	// claimed task's owner principal (not the HTTP caller's) for owner-scoped
	// Snapshot reads and failure reconciliation below.
	ownerPrincipal, err := resolveClaimOwnerPrincipal(ctx, principal, claim.Task.UserID, r.identity.TaskPrincipal)
	if err != nil {
		return r.failModelStep(ctx, lease, "failed", "claimed model-step task owner is unavailable")
	}
	principal = ownerPrincipal
	// A previous attempt may have settled the billing order and then lost the
	// task result (process death, persistent terminal-write failure, expired
	// lease). The provider already ran and was charged once; calling it again
	// could double-call and cannot settle a different actual. Fail closed with
	// provider evidence instead of re-executing or auto-refunding.
	if snap, snapErr := r.tasks.Snapshot(ctx, principal, claim.Task.TaskID); snapErr != nil {
		return snapErr
	} else if snap.Billing.Status == "settled" {
		if err := r.failModelStepWithEvidence(ctx, lease, taskapi.Completion{
			Status:            "failed",
			Error:             "model-step result was lost after billing settlement; the step was not re-executed",
			ProviderSucceeded: true, ResultPersistenceFailed: true,
		}); err != nil {
			return err
		}
		return &agentWorkerModelStepError{Code: agentWorkerCodeInternal,
			Message: "model-step result was lost after billing settlement; the step was not re-executed"}
	}
	// A reclaimed task (Attempts > 1) or one carrying a provider request id
	// means an earlier execution may already have dispatched the upstream
	// request. Text protocols are synchronous one-shot calls: they expose no
	// request id/poll endpoint to establish whether the provider executed, so
	// an unknown outcome over a prior attempt cannot be reconciled. Fail closed
	// instead of dispatching again; never retry, settle or invent a result.
	if claim.Task.Attempts > 1 || strings.TrimSpace(claim.Task.ProviderRequestID) != "" {
		if err := r.failModelStep(ctx, lease, "failed",
			"model-step task was reclaimed after an earlier dispatch attempt; the provider outcome is unknown and the step was not re-executed"); err != nil {
			return err
		}
		return &agentWorkerModelStepError{Code: agentWorkerCodeInternal,
			Message: "model-step task was reclaimed; unknown provider outcome was not retried"}
	}
	// Provider reasoning is deliberately not read or stored: the frozen
	// model-step contract carries only text and tool calls (see
	// storedModelStepResult).
	var (
		text      string
		toolCalls []map[string]any
		rawUsage  map[string]any
	)
	if agentAdapter, ok := adapter.(protocolapi.AgentAdapter); ok {
		var requestMap map[string]any
		if err := json.Unmarshal(input.Request, &requestMap); err != nil || requestMap == nil {
			return r.failMalformedModelStep(ctx, lease, "frozen model-step request is malformed")
		}
		if len(request.Tools) > 0 {
			resolvedTools, rerr := resolveModelStepTools(r.catalog, request.Tools)
			if rerr != nil {
				return r.failMalformedModelStep(ctx, lease, rerr.Error())
			}
			if len(resolvedTools) > 0 {
				requestMap["resolved_tools"] = resolvedTools
			}
		}
		agentContext := protocolapi.AgentRequestContext{
			BaseURL: credentials.BaseURL, Model: plan.Model, Request: requestMap,
		}
		var agentSpec protocolapi.RequestSpec
		if assetAdapter, ok := adapter.(textadapter.AssetAgentAdapter); ok {
			// Ownership comes from the durable Task claim, never from the model
			// request. The resolver pins the requested asset version and signs a
			// read URL only for the run owner; no URL enters the frozen request,
			// Task input, fingerprint, prompt text or error.
			agentSpec, err = assetAdapter.BuildAgentWithAssets(ctx, agentContext, r.textAssetResolver(claim.Task.UserID))
		} else {
			agentSpec, err = agentAdapter.BuildAgent(ctx, agentContext)
		}
		if err != nil {
			return r.failMalformedModelStep(ctx, lease, "model-step request is invalid or its asset content is not authorized")
		}
		// Text agent protocol adapters are synchronous one-shot HTTP calls:
		// BuildAgent emits stream:false, AgentResult has no provider request id
		// and the text adapters expose no poll/cancel endpoint
		// (Metadata.DetachedPolling and IdempotentCreate are false). There is
		// therefore no safe probe that could learn whether the upstream executed
		// after a transport error. Fail closed: never auto-retry an unknown
		// outcome, never settle or report success. The terminal failure is
		// written under a detached bounded context so a timed-out executor
		// cannot leave the task running and re-claimable.
		//
		// Residual limitation: if the provider accepted the call and even this
		// failure write cannot be persisted (process death or store outage),
		// the lease eventually expires. A later reclaim is refused before any
		// dispatch by the reclaimed-attempt guard (Attempts > 1) and failed with
		// an unknown-outcome record rather than calling the provider twice. A
		// crash before the first dispatch is conservatively failed the same way.
		started := time.Now()
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, agentSpec, extraHeaders)
		elapsed := time.Since(started).Milliseconds()
		recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
			UserID: claim.Task.UserID, TaskID: claim.Task.TaskID, ChannelID: claim.Task.ChannelID,
			Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
			Operation: "agent", Method: agentSpec.Method, EndpointPath: agentSpec.Path,
			Status: callLogStatus(err), HTTPStatus: wire.Status, LatencyMS: elapsed,
			ErrorSummary: callLogErrorSummary(err),
		})
		if err != nil {
			if failErr := r.failModelStep(ctx, lease, "failed",
				"provider model request failed or its outcome is unknown; the step was not retried"); failErr != nil {
				return failErr
			}
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal,
				Message: "model-step provider outcome is unknown; the step was failed without retry"}
		}
		parsed, err := agentAdapter.ParseAgent(ctx, wire.Body)
		if err != nil {
			return r.failMalformedModelStep(ctx, lease, "provider model response was invalid")
		}
		text, toolCalls, rawUsage = parsed.Text, parsed.ToolCalls, parsed.Usage
	} else {
		for _, message := range request.Messages {
			if strings.HasPrefix(message.Content, canonicalModelContentMarker) {
				return r.failMalformedModelStep(ctx, lease, "text protocol adapter cannot carry canonical content or asset references")
			}
		}
		genRequest := protocolapi.GenerationRequest{
			Capability: protocolapi.Capability("text"), Model: plan.Model, Operation: "text",
			Instructions: request.System, Extra: map[string]any{"max_tokens": request.MaxOutputTokens},
		}
		for _, message := range request.Messages {
			genRequest.Messages = append(genRequest.Messages, protocolapi.Message{Role: message.Role, Content: message.Content})
		}
		createSpec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{BaseURL: credentials.BaseURL, Request: genRequest})
		if err != nil {
			return r.failMalformedModelStep(ctx, lease, "provider create request is unsupported")
		}
		started := time.Now()
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, createSpec, extraHeaders)
		elapsed := time.Since(started).Milliseconds()
		recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
			UserID: claim.Task.UserID, TaskID: claim.Task.TaskID, ChannelID: claim.Task.ChannelID,
			Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
			Operation: "text", Method: createSpec.Method, EndpointPath: createSpec.Path,
			Status: callLogStatus(err), HTTPStatus: wire.Status, LatencyMS: elapsed,
			ErrorSummary: callLogErrorSummary(err),
		})
		if err != nil {
			if failErr := r.failModelStep(ctx, lease, "failed",
				"provider model request failed or its outcome is unknown; the step was not retried"); failErr != nil {
				return failErr
			}
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal,
				Message: "model-step provider outcome is unknown; the step was failed without retry"}
		}
		created, err := parseCreate(ctx, adapter, genRequest, wire.Body)
		if err != nil {
			return r.failMalformedModelStep(ctx, lease, "provider model response was invalid")
		}
		status := strings.ToLower(strings.TrimSpace(string(created.Status)))
		switch status {
		case "failed", "cancelled", "canceled":
			if err := r.failModelStep(ctx, lease, "failed", "provider reported the model step as failed"); err != nil {
				return err
			}
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "provider reported the model step as failed"}
		case "succeeded":
		default:
			if err := r.failModelStep(ctx, lease, "failed", "text provider returned an unsupported asynchronous status"); err != nil {
				return err
			}
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "text provider returned an unsupported asynchronous status"}
		}
		if created.Result == nil {
			if err := r.failModelStepWithEvidence(ctx, lease, taskapi.Completion{
				Status: "failed", Error: "provider returned success without a text result", ProviderSucceeded: true,
			}); err != nil {
				return err
			}
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "provider returned success without a text result"}
		}
		text, rawUsage = created.Result.Text, created.Result.Usage
	}
	reading := providerUsage(rawUsage, request, plan.Model)
	usage := reading.Settlement
	var stored storedModelStepResult
	stored.StepID = input.StepID
	stored.Text = text
	stored.StopReason = "stop"
	if len(toolCalls) > 0 {
		stored.ToolCalls = toolCalls
		stored.StopReason = "tool_use"
	}
	stored.Usage = reading.Reported
	body, err := json.Marshal(stored)
	if err != nil {
		if failErr := r.failModelStepWithEvidence(ctx, lease, taskapi.Completion{
			Status: "failed", Error: "model-step result could not be persisted", ProviderSucceeded: true, ResultPersistenceFailed: true,
		}); failErr != nil {
			return failErr
		}
		return &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "model-step result could not be persisted"}
	}
	var lastErr error
	for attempt := 0; attempt < agentModelStepCompletionAttempts; attempt++ {
		lastErr = r.completeModelStep(ctx, lease, taskapi.Completion{
			Status: "succeeded", ResultJSON: string(body), Usage: usage,
		})
		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, taskapi.ErrLeaseLost) || errors.Is(lastErr, taskapi.ErrLeaseInvalid) {
			return lastErr
		}
		if attempt == agentModelStepCompletionAttempts-1 {
			break
		}
		// CompleteClaimed already converges an order that Billing settled
		// before a lost task write; a small retry also resolves a transient
		// state write while the same fenced lease is still live. Refresh the
		// fence first: a retry after Billing settlement must stay attributable to
		// this worker and converge the same order and same result body without
		// charging again.
		renewed, renewErr := r.tasks.RenewClaimed(ctx, lease, r.leaseTTL)
		if renewErr != nil {
			if errors.Is(renewErr, taskapi.ErrLeaseLost) || errors.Is(renewErr, taskapi.ErrLeaseInvalid) {
				return renewErr
			}
			return errors.Join(lastErr, renewErr)
		}
		lease = renewed
		select {
		case <-ctx.Done():
			return lastErr
		case <-time.After(agentModelStepRetryDelay):
		}
	}
	return r.failUnpersistedModelStep(ctx, principal, lease, lastErr)
}

// agentModelStepReasoningCanonical is the closed canonical reasoning vocabulary
// accepted at the Go model-step boundary ("off" and empty both mean no
// reasoning). The per-model supported subset is validated by the Node snapshot
// against the published revision capability; the protocol adapter further
// rejects a canonical level its wire format cannot express.
func agentModelStepReasoningCanonical(level string) bool {
	switch level {
	case "", "off", "minimal", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}

func (r *agentModelStepRunner) completeModelStep(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	if r.completeClaimed != nil {
		return r.completeClaimed(ctx, lease, completion)
	}
	return r.tasks.CompleteClaimed(ctx, lease, completion)
}

// textAssetResolver authorizes one pinned canonical asset part for the durable
// task owner through the Assets public API. The model request and the worker
// never supply the owner, a URL or a version replacement: Pin checks ownership
// and the exact version, Get checks the catalog kind, Resource checks resource
// ownership and ResolveProviderURL signs a provider-lifetime read URL (the
// assets provider_access_url_ttl_seconds policy leaf) for that owner only.
func (r *agentModelStepRunner) textAssetResolver(ownerUserID string) textadapter.AssetResolver {
	return func(ctx context.Context, ref, version, kind string) (textadapter.ResolvedAsset, error) {
		if r == nil || r.assets == nil || strings.TrimSpace(ownerUserID) == "" {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset resolver is not wired")
		}
		assetID := strings.TrimSpace(ref)
		pinnedVersion, ok := parsePinnedAssetVersion(version)
		if !ok || assetID == "" || !modelStepAssetKind(kind) {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset reference is invalid")
		}
		pinned, err := r.assets.Pin(ctx, ownerUserID, assetID, pinnedVersion)
		if err != nil {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset version is not available to the run owner")
		}
		if pinned.ID == "" || pinned.AssetID != assetID || pinned.Version != pinnedVersion ||
			strings.TrimSpace(pinned.ResourceID) == "" {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset version does not match the pinned reference")
		}
		asset, err := r.assets.Get(ctx, ownerUserID, assetID)
		if err != nil || asset.ID != assetID || asset.OwnerUserID != ownerUserID || !strings.EqualFold(asset.Kind, kind) {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset is not owned by the run owner or has a different kind")
		}
		resource, err := r.assets.Resource(ctx, ownerUserID, pinned.ResourceID)
		if err != nil || resource.ID != pinned.ResourceID || resource.UserID != ownerUserID ||
			!strings.EqualFold(strings.TrimSpace(resource.Kind), kind) {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset resource is not owned by the run owner or has a different kind")
		}
		resolved, err := r.assets.ResolveProviderURL(ctx, ownerUserID, resource.ID, "file")
		if err != nil || strings.TrimSpace(resolved.URL) == "" {
			return textadapter.ResolvedAsset{}, errors.New("model-step asset read URL is unavailable")
		}
		return textadapter.ResolvedAsset{URL: resolved.URL}, nil
	}
}

// parsePinnedAssetVersion accepts the decimal version or its documented "vN"
// form; anything else is refused before any Assets lookup.
func parsePinnedAssetVersion(raw string) (int32, bool) {
	value := strings.TrimSpace(raw)
	if strings.HasPrefix(value, "v") || strings.HasPrefix(value, "V") {
		value = value[1:]
	}
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil || parsed <= 0 {
		return 0, false
	}
	return int32(parsed), true
}

func modelStepAssetKind(kind string) bool {
	switch kind {
	case "image", "video", "audio", "file":
		return true
	}
	return false
}

// failModelStep records one terminal failed/canceled task with a bounded
// context detached from the executor deadline, so a timed-out transport error
// cannot leave the task running and re-claimable. A lease loss is returned
// unchanged instead of retrying a write this worker no longer owns.
func (r *agentModelStepRunner) failModelStep(ctx context.Context, lease taskapi.Lease, status, reason string) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentModelStepFailureTimeout)
	defer cancel()
	var lastErr error
	for attempt := 0; attempt < agentModelStepCompletionAttempts; attempt++ {
		lastErr = r.tasks.FailClaimed(persistCtx, lease, status, reason)
		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, taskapi.ErrLeaseLost) || errors.Is(lastErr, taskapi.ErrLeaseInvalid) ||
			persistCtx.Err() != nil || attempt == agentModelStepCompletionAttempts-1 {
			return lastErr
		}
		select {
		case <-persistCtx.Done():
			return lastErr
		case <-time.After(agentModelStepRetryDelay):
		}
	}
	return lastErr
}

// failMalformedModelStep persists a terminal failure for a request/protocol
// problem before any provider call and returns a stop error.
func (r *agentModelStepRunner) failMalformedModelStep(ctx context.Context, lease taskapi.Lease, reason string) error {
	if err := r.failModelStep(ctx, lease, "failed", reason); err != nil {
		return err
	}
	return &agentWorkerModelStepError{Code: agentWorkerCodeInvalidValue,
		Message: "model-step request or provider protocol is invalid"}
}

// failModelStepWithEvidence writes a failure carrying provider evidence under a
// detached bounded context. Billing reads this evidence so a provider success
// is not auto-refunded after the result could not be persisted.
func (r *agentModelStepRunner) failModelStepWithEvidence(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentModelStepFailureTimeout)
	defer cancel()
	var lastErr error
	for attempt := 0; attempt < agentModelStepCompletionAttempts; attempt++ {
		lastErr = r.tasks.FailClaimedWithEvidence(persistCtx, lease, completion)
		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, taskapi.ErrLeaseLost) || errors.Is(lastErr, taskapi.ErrLeaseInvalid) ||
			persistCtx.Err() != nil || attempt == agentModelStepCompletionAttempts-1 {
			return lastErr
		}
		select {
		case <-persistCtx.Done():
			return lastErr
		case <-time.After(agentModelStepRetryDelay):
		}
	}
	return lastErr
}

// failUnpersistedModelStep runs after all CompleteClaimed attempts failed even
// though the provider returned a real result. It first checks whether the task
// actually became terminal (a committed write whose reply was lost), then fails
// closed with provider evidence so the settled charge stands and the provider
// is never called again for this step. The result body is lost; only a failed
// task with evidence is recorded, never an invented success.
func (r *agentModelStepRunner) failUnpersistedModelStep(ctx context.Context, principal taskapi.Principal, lease taskapi.Lease, lastErr error) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentModelStepFailureTimeout)
	defer cancel()
	if snap, snapErr := r.tasks.Snapshot(persistCtx, principal, lease.TaskID); snapErr == nil {
		switch snap.Execution.Status {
		case "succeeded":
			return nil
		case "failed", "canceled":
			return &agentWorkerModelStepError{Code: agentWorkerCodeInternal, Message: "model-step task ended without a persisted result"}
		}
	}
	completion := taskapi.Completion{
		Status:            "failed",
		Error:             "model-step result could not be persisted after the provider succeeded; the step was not re-executed",
		ProviderSucceeded: true, ResultPersistenceFailed: true,
	}
	if err := r.failModelStepWithEvidence(ctx, lease, completion); err != nil {
		if snap, snapErr := r.tasks.Snapshot(persistCtx, principal, lease.TaskID); snapErr == nil && snap.Execution.Status == "succeeded" {
			return nil
		}
		return errors.Join(lastErr, err)
	}
	return &agentWorkerModelStepError{Code: agentWorkerCodeInternal,
		Message: "model-step result could not be persisted after the provider succeeded; the step failed without re-execution"}
}

// providerUsageReading is the settled numeric usage of one model step plus the
// presence-aware usage persisted in the Task result and returned to the
// worker. Settlement keeps using taskapi.Usage: a cache counter the provider
// omitted and an explicit zero both settle as 0, exactly as before. In
// Reported, a nil cache pointer means the provider did not report that counter
// while a pointer to 0 is an explicit zero reading.
type providerUsageReading struct {
	Settlement taskapi.Usage
	Reported   agentWorkerModelUsage
}

// providerUsage converts the provider-neutral usage map into Task's four token
// counters and the presence-aware worker usage. InputTokens includes cached
// and cache-write tokens (Billing subtracts them before pricing), matching the
// existing pricing contract. When a text provider omitted usage entirely,
// settle conservatively at the quoted prompt/output estimate instead of
// silently charging zero.
//
// Only the existing known keys are read; no provider alias is added here. The
// cache fields are alternative readings of the same metric and must never be
// added together:
//   - cached_tokens is the direct reading. When it is present (including an
//     explicit 0), it wins: cache_read_input_tokens is ignored and no nested
//     prompt/input-token detail may override the explicit value.
//   - cache_read_input_tokens (Anthropic-style, separate from input_tokens) is
//     used only when cached_tokens is absent. A positive value is added to both
//     CachedTokens and InputTokens as before; an explicit 0 is still reported
//     as zero and blocks the nested fallback.
//   - prompt_tokens_details.cached_tokens (then input_tokens_details
//     .cached_tokens) is a fallback only when neither direct cache field is
//     present. It never changes InputTokens.
//   - cache_write_tokens and cache_creation_input_tokens follow the same
//     direct-wins rules for the cache-write counter.
func providerUsage(raw map[string]any, request modelStepRequestObject, _ string) providerUsageReading {
	usage := taskapi.Usage{}
	var cached, cacheWrite *int64
	if raw != nil {
		usage.InputTokens = firstInt(raw, "input_tokens", "prompt_tokens")
		usage.OutputTokens = firstInt(raw, "output_tokens", "completion_tokens")

		directCached, hasDirectCached := firstIntPresent(raw, "cached_tokens")
		cacheRead, hasCacheRead := firstIntPresent(raw, "cache_read_input_tokens")
		switch {
		case hasDirectCached:
			// Direct reading: an explicit 0 is preserved and nothing is added.
			value := directCached
			usage.CachedTokens = value
			cached = &value
		case hasCacheRead:
			// Anthropic-style counter is separate from input_tokens, so a
			// positive reading is part of both cache-hit and input totals. An
			// explicit 0 is still a reading and blocks the nested fallback.
			value := int64(0)
			if cacheRead > 0 {
				value = cacheRead
				usage.InputTokens += cacheRead
			}
			usage.CachedTokens = value
			cached = &value
		default:
			if value, ok := nestedCachedTokens(raw); ok {
				usage.CachedTokens = value
				cached = &value
			}
		}

		directCacheWrite, hasDirectCacheWrite := firstIntPresent(raw, "cache_write_tokens")
		cacheCreation, hasCacheCreation := firstIntPresent(raw, "cache_creation_input_tokens")
		switch {
		case hasDirectCacheWrite:
			value := directCacheWrite
			usage.CacheWriteTokens = value
			cacheWrite = &value
		case hasCacheCreation:
			value := int64(0)
			if cacheCreation > 0 {
				value = cacheCreation
				usage.InputTokens += cacheCreation
			}
			usage.CacheWriteTokens = value
			cacheWrite = &value
		}
	}
	if usage.InputTokens <= 0 && usage.OutputTokens <= 0 {
		total := request.System
		for _, message := range request.Messages {
			total += "\n" + message.Content
		}
		usage.InputTokens = int64((utf8.RuneCountInString(total) + 3) / 4)
		usage.OutputTokens = request.MaxOutputTokens
	}
	return providerUsageReading{
		Settlement: usage,
		Reported: agentWorkerModelUsage{
			InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			CachedTokens: cached, CacheWriteTokens: cacheWrite,
		},
	}
}

// firstIntPresent returns the first numeric value among keys and whether one
// was present. Missing keys and non-numeric values are skipped exactly like
// firstInt, so a malformed field is treated as absent rather than as zero.
func firstIntPresent(raw map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		if value, ok := raw[key]; ok {
			if n, ok := numericJSONInt(value); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func firstInt(raw map[string]any, keys ...string) int64 {
	n, _ := firstIntPresent(raw, keys...)
	return n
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

// nestedCachedTokens returns the first nested cache-hit reading
// (prompt_tokens_details, then input_tokens_details) and whether one was
// present. An explicit nested zero is reported as a present zero.
func nestedCachedTokens(raw map[string]any) (int64, bool) {
	for _, outer := range []string{"prompt_tokens_details", "input_tokens_details"} {
		if details, ok := raw[outer].(map[string]any); ok {
			if n, ok := numericJSONInt(details["cached_tokens"]); ok {
				return n, true
			}
		}
	}
	return 0, false
}
