package assembly

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/billing"
	billingrefund "bashart/backend/capability/billing/refund"
	"bashart/backend/capability/channeladmin"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider"
	providerapi "bashart/backend/capability/provider/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
)

// WorkerRuntime is the W1 worker use case: claim, fence, call the provider,
// materialize results into assets, settle exactly, or leave a failed task for
// billing's 40 minute auto-refund scan.
type WorkerRuntime struct {
	tasks        taskRuntime
	provider     *provider.Module
	protocol     *protocol.Module
	channels     *channeladmin.Module
	generation   *generation.Module
	assets       *assets.Module
	billing      *billing.Module
	outbound     *outbound.Client
	now          func() time.Time
	workerID     string
	consumerKind string
	lease        time.Duration
	// pollInterval overrides the capability polling cadence when positive.
	// Zero (the production setting) follows the polling state machine's
	// Interval/NextPollAt, derived from the adapter's real execution fact.
	pollInterval time.Duration
	// pollTimeout caps one task's polling lifetime. Zero leaves the task
	// execution timeout as the only cap; the effective timeout is the smaller
	// of the two.
	pollTimeout time.Duration
	policy      workerPolicy
	// interceptor rewrites only the user-visible failure reason before it is
	// persisted as the task completion error. It never sees the upstream body,
	// the recorded call log entry or the audit record. A nil interceptor passes
	// the text through unchanged.
	interceptor textInterceptor
	// Limiter optionally bounds concurrent upstream executions per channel.
	// Nil disables per-channel limiting.
	Limiter *ChannelLimiter
	// ChannelLimit resolves the current concurrency limit for one channelID.
	// A non-positive result or nil function leaves the channel unlimited.
	ChannelLimit func(ctx context.Context, channelID string) (int, error)
	// Report receives loop-level failures. Reconciliation/refund failures are
	// reported here instead of being dropped; the next tick retries them.
	Report func(error)
}

// workerPolicy is the narrow policy reader the worker validates its task
// execution limits through.
type workerPolicy interface {
	Limit(ctx context.Context, key string) (int64, error)
}

// taskRuntime is the narrow task-aggregate surface the worker drives. The
// concrete *task.Module satisfies it; tests inject a recording double so the
// failure-reason projection can be asserted without a real store.
type taskRuntime interface {
	DeliverPending(ctx context.Context, workerID string, limit int) (int, error)
	ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error)
	FenceClaimed(ctx context.Context, taskID, workerID string) (taskapi.Lease, error)
	RenewClaimed(ctx context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error)
	MarkAccepted(ctx context.Context, lease taskapi.Lease, providerRequestID string) error
	CompleteClaimed(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error
	FailClaimed(ctx context.Context, lease taskapi.Lease, status, reason string) error
	FailClaimedWithEvidence(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error
}

// textInterceptor rewrites one user-visible error/response text. The policy
// reader decides whether the replacement rules apply; the caller applies the
// result only to the visible projection, never to an upstream body or a log.
type textInterceptor interface {
	Intercept(ctx context.Context, text string) string
}

// interceptReason applies the configured interception rules to a user-visible
// failure reason. A missing interceptor, a reader error or a non-matching
// rule leaves the original text in place (fail closed: no rewrite).
func (r *WorkerRuntime) interceptReason(ctx context.Context, reason string) string {
	if r.interceptor == nil {
		return reason
	}
	return r.interceptor.Intercept(ctx, reason)
}

// defaultTaskExecutionTimeout is the worker-owned fallback for one task
// execution when task.execution_timeout_seconds has no row. W5 deliberately
// left that key unseeded in s2SettingSpecs because the consuming capability
// owns its timeout policy. A missing row on a fresh install must still bound
// execution: 30s is positive and small enough to fail a stuck task instead of
// waiting forever, and it matches the 30s value the S2 flow tests write through
// the real policy module. It is intentionally not a policysettings default.
const defaultTaskExecutionTimeout = 30 * time.Second

// taskExecutionTimeout reads the worker's execution timeout policy. A missing
// row is an expected fresh-install state, so it resolves to the consumer-owned
// bound; every other result keeps fail-closed behaviour and is returned to the
// caller for reporting instead of being silently replaced.
func (r *WorkerRuntime) taskExecutionTimeout(ctx context.Context) (time.Duration, error) {
	if r.policy == nil {
		return 0, errors.New("worker: task policy is not wired")
	}
	seconds, err := r.policy.Limit(ctx, policysettingsapi.KeyTaskExecutionTimeoutSeconds)
	if errors.Is(err, policysettingsapi.ErrMissingKey) {
		return defaultTaskExecutionTimeout, nil
	}
	if err != nil {
		return 0, fmt.Errorf("worker: task execution timeout setting: %w", err)
	}
	if seconds <= 0 {
		return 0, errors.New("worker: task execution timeout setting must be positive")
	}
	return time.Duration(seconds) * time.Second, nil
}

// Run does two jobs concurrently until ctx is cancelled: it dynamically scales
// up to KeyTaskMaxConcurrency independent claim/execute loops, and it runs one
// maintenance loop that applies due refunds and pending terminal deliveries.
// Each loop is a standard library goroutine that drains before Run returns.
func (r *WorkerRuntime) Run(ctx context.Context, idle time.Duration) {
	if idle <= 0 {
		idle = 500 * time.Millisecond
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.runMaintenanceLoop(ctx, idle, func(ctx context.Context) {
			if _, err := r.ProcessRefunds(ctx); err != nil && ctx.Err() == nil {
				r.report(fmt.Errorf("worker refunds: %w", err))
			}
			if _, err := r.tasks.DeliverPending(ctx, r.workerID, 20); err != nil && ctx.Err() == nil {
				r.report(fmt.Errorf("worker deliveries: %w", err))
			}
		})
	}()
	go func() {
		defer wg.Done()
		r.runExecutionController(ctx, idle, r.RunOnce)
	}()
	wg.Wait()
}

// runExecutionController keeps the execution pool scaled to
// KeyTaskMaxConcurrency, refreshing the policy on the idle cadence until ctx is
// cancelled. On increase it spawns new slot goroutines; on decrease it cancels
// excess slot contexts so they exit gracefully after any in-flight runOnce
// finishes without interrupting it. A policy read failure is reported and keeps
// the current pool running (or retries on the idle cadence when no slots are
// running). All slot goroutines drain before returning.
func (r *WorkerRuntime) runExecutionController(ctx context.Context, idle time.Duration, runOnce func(context.Context) (bool, error)) {
	if idle <= 0 {
		idle = 500 * time.Millisecond
	}
	var wg sync.WaitGroup
	var slots []context.CancelFunc
	defer func() {
		for _, cancel := range slots {
			cancel()
		}
		wg.Wait()
	}()
	scale := func(limit int) {
		for len(slots) < limit {
			slotCtx, cancel := context.WithCancel(ctx)
			slots = append(slots, cancel)
			wg.Add(1)
			go func() {
				defer wg.Done()
				r.runExecutionSlot(ctx, slotCtx, idle, runOnce)
			}()
		}
		for len(slots) > limit {
			idx := len(slots) - 1
			cancel := slots[idx]
			slots[idx] = nil
			slots = slots[:idx]
			cancel()
		}
	}
	for {
		if ctx.Err() != nil {
			return
		}
		limit, err := r.concurrencyLimit(ctx)
		if err != nil {
			if ctx.Err() == nil {
				r.report(fmt.Errorf("worker execute: %w", err))
			}
		} else {
			scale(limit)
		}
		if waitContext(ctx, idle) != nil {
			return
		}
	}
}

// runExecutionPool runs exactly limit claim/execute loops concurrently until
// ctx is cancelled. Each loop keeps claiming while runOnce reports work,
// waits idle after an empty or failed pass, and reports failures. A long task
// in one loop never stops a free loop from taking queued work. The wait group
// is always drained before returning, so cancellation leaves no goroutine
// behind.
func (r *WorkerRuntime) runExecutionPool(ctx context.Context, limit int, idle time.Duration, runOnce func(context.Context) (bool, error)) {
	if limit < 1 {
		return
	}
	var wg sync.WaitGroup
	for slot := 0; slot < limit; slot++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.runExecutionSlot(ctx, ctx, idle, runOnce)
		}()
	}
	wg.Wait()
}

// runExecutionSlot runs one claim/execute loop until slotCtx is cancelled. It
// passes the parent ctx to runOnce so scaling down a slot lets any in-flight
// execution finish before the slot exits.
func (r *WorkerRuntime) runExecutionSlot(ctx, slotCtx context.Context, idle time.Duration, runOnce func(context.Context) (bool, error)) {
	for {
		if slotCtx.Err() != nil {
			return
		}
		processed, err := runOnce(ctx)
		if err != nil {
			if ctx.Err() == nil {
				r.report(fmt.Errorf("worker execute: %w", err))
			}
			if waitContext(slotCtx, idle) != nil {
				return
			}
			continue
		}
		if !processed && waitContext(slotCtx, idle) != nil {
			return
		}
	}
}

// runMaintenanceLoop runs the maintenance pass, then waits idle. It runs
// independently of task execution so a long provider poll cannot starve
// refunds or delivery.
func (r *WorkerRuntime) runMaintenanceLoop(ctx context.Context, idle time.Duration, maintenance func(context.Context)) {
	for {
		if ctx.Err() != nil {
			return
		}
		maintenance(ctx)
		if waitContext(ctx, idle) != nil {
			return
		}
	}
}

// concurrencyLimit reads and validates the task max concurrency policy. Run
// reads it once per execution wave; RunOnce also reads it so a direct one-shot
// caller rejects an invalid setting before claiming a task.
func (r *WorkerRuntime) concurrencyLimit(ctx context.Context) (int, error) {
	if r.policy == nil {
		return 0, errors.New("worker: task policy is not wired")
	}
	maxConcurrency, err := r.policy.Limit(ctx, policysettingsapi.KeyTaskMaxConcurrency)
	if err != nil {
		return 0, fmt.Errorf("worker: task max concurrency setting: %w", err)
	}
	if maxConcurrency < 1 {
		return 0, errors.New("worker: task max concurrency setting must be at least 1")
	}
	return int(maxConcurrency), nil
}

// acquireChannelSlot acquires a per-channel execution slot when both Limiter
// and ChannelLimit are configured and channelID is non-empty.
func (r *WorkerRuntime) acquireChannelSlot(ctx context.Context, channelID string) (func(), error) {
	if r.Limiter == nil || r.ChannelLimit == nil || strings.TrimSpace(channelID) == "" {
		return noopChannelRelease, nil
	}
	limit, err := r.ChannelLimit(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("worker: channel %s concurrency limit: %w", channelID, err)
	}
	return r.Limiter.Acquire(ctx, channelID, limit)
}

func (r *WorkerRuntime) report(err error) {
	if err != nil && r.Report != nil {
		r.Report(err)
	}
}

// RunOnce claims at most one task, fences it before any provider call, executes
// it, and returns processed=true when a task was claimed.
func (r *WorkerRuntime) RunOnce(ctx context.Context) (bool, error) {
	executionTimeout, err := r.taskExecutionTimeout(ctx)
	if err != nil {
		return false, err
	}
	if _, err := r.concurrencyLimit(ctx); err != nil {
		return false, err
	}
	claim, err := r.tasks.ClaimScoped(ctx, r.consumerKind, "", "", r.workerID, r.lease)
	if errors.Is(err, taskapi.ErrNoTask) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rule := claim.Task
	// Fencing failure releases the lease inside the task capability and MUST
	// abort here. There is no boolean success flag to ignore.
	lease, err := r.tasks.FenceClaimed(ctx, rule.TaskID, r.workerID)
	if err != nil {
		// The lease was already claimed, but it was not processed. Returning
		// false keeps the loop on its idle cadence instead of spinning on a
		// persistent fence failure.
		return false, err
	}
	// Refresh the lease before any provider work and read back the durable
	// cancellation request. A cancel that was recorded while this worker was
	// between claim and execution must stop it before upstream submission.
	lease, err = r.tasks.RenewClaimed(ctx, lease, r.lease)
	if err != nil {
		return true, err
	}
	if lease.CancelRequested {
		return true, r.cancel(ctx, lease, "canceled by owner")
	}
	var input preparedInput
	var plan preparedPlan
	if err := json.Unmarshal([]byte(rule.InputJSON), &input); err != nil {
		return true, r.fail(ctx, lease, "stored input snapshot is malformed")
	}
	if err := json.Unmarshal([]byte(rule.PlanJSON), &plan); err != nil {
		return true, r.fail(ctx, lease, "stored plan snapshot is malformed")
	}
	adapter, ok := r.protocol.Resolve(plan.Protocol)
	if !ok {
		return true, r.fail(ctx, lease, "provider protocol adapter is unavailable")
	}
	credentials, err := r.channels.Credentials(ctx, rule.ChannelID)
	if err != nil || strings.TrimSpace(credentials.BaseURL) == "" {
		return true, r.fail(ctx, lease, "provider channel credentials are unavailable")
	}
	extraHeaders := map[string]string{}
	if strings.TrimSpace(credentials.APIKey) != "" {
		extraHeaders["Authorization"] = "Bearer " + strings.TrimSpace(credentials.APIKey)
	}
	genRequest, err := r.generationRequest(ctx, lease, plan, input)
	if err != nil {
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		return true, r.fail(ctx, lease, "generation request could not be built from the stored snapshot")
	}
	var releaseChannel func()
	acquireChannel := func() error {
		if releaseChannel != nil {
			return nil
		}
		rel, err := r.acquireChannelSlot(ctx, rule.ChannelID)
		if err != nil {
			return err
		}
		releaseChannel = rel
		return nil
	}
	defer func() {
		if releaseChannel != nil {
			releaseChannel()
		}
	}()
	providerTaskID := strings.TrimSpace(rule.ProviderRequestID)
	if providerTaskID == "" {
		createSpec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{
			BaseURL: credentials.BaseURL, Request: genRequest,
		})
		if err != nil {
			return true, r.fail(ctx, lease, "provider create request is unsupported")
		}
		if err := acquireChannel(); err != nil {
			return true, err
		}
		started := time.Now()
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, createSpec, extraHeaders)
		elapsed := time.Since(started).Milliseconds()
		if err != nil {
			recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
				UserID: lease.UserID, TaskID: lease.TaskID, ChannelID: rule.ChannelID,
				Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
				Operation: "create", Method: createSpec.Method, EndpointPath: createSpec.Path,
				Status: "failed", HTTPStatus: wire.Status, LatencyMS: elapsed,
				ErrorSummary: callLogErrorSummary(err),
			})
			return true, r.fail(ctx, lease, "provider create request failed")
		}
		created, err := parseCreate(ctx, adapter, genRequest, wire.Body)
		if err != nil {
			recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
				UserID: lease.UserID, TaskID: lease.TaskID, ChannelID: rule.ChannelID,
				Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
				Operation: "create", Method: createSpec.Method, EndpointPath: createSpec.Path,
				Status: "failed", HTTPStatus: wire.Status, LatencyMS: elapsed,
				ErrorSummary: callLogErrorSummary(err),
			})
			return true, r.fail(ctx, lease, "provider create response was invalid")
		}
		recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
			UserID: lease.UserID, TaskID: lease.TaskID, ChannelID: rule.ChannelID,
			Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
			Operation: "create", Method: createSpec.Method, EndpointPath: createSpec.Path,
			ProviderRequestID: strings.TrimSpace(created.TaskID),
			Status: "succeeded", HTTPStatus: wire.Status, LatencyMS: elapsed,
		})
		status := strings.ToLower(string(created.Status))
		switch status {
		case "failed", "cancelled", "canceled":
			return true, r.fail(ctx, lease, "provider rejected the task")
		case "succeeded":
			if created.Result == nil {
				return true, r.failAfterProviderSuccess(ctx, lease, "provider returned success without a result", false)
			}
			return true, r.completeResult(ctx, lease, plan.Capability, created.Result, plan.Settle.taskUsage())
		default:
			providerTaskID = strings.TrimSpace(created.TaskID)
			if providerTaskID == "" {
				return true, r.fail(ctx, lease, "provider returned no task id")
			}
			if err := r.tasks.MarkAccepted(ctx, lease, providerTaskID); err != nil {
				return true, err
			}
		}
	}
	if err := acquireChannel(); err != nil {
		return true, err
	}
	return true, r.poll(ctx, lease, adapter, credentials.BaseURL, rule.ChannelID, plan, genRequest, providerTaskID, extraHeaders, executionTimeout)
}

func parseCreate(ctx context.Context, adapter protocolapi.Adapter, request protocolapi.GenerationRequest, body []byte) (protocolapi.CreateResult, error) {
	if aware, ok := adapter.(protocolapi.RequestAwareCreateParser); ok {
		return aware.ParseCreateWithRequest(ctx, request, body)
	}
	return adapter.ParseCreate(ctx, body)
}

func (r *WorkerRuntime) generationRequest(ctx context.Context, lease taskapi.Lease, plan preparedPlan, input preparedInput) (protocolapi.GenerationRequest, error) {
	request := protocolapi.GenerationRequest{
		Capability: protocolapi.Capability(plan.Capability), Model: plan.Model,
		Prompt: input.Prompt, Operation: plan.Operation, Resolution: plan.Resolution,
		Duration: int(plan.VideoSeconds), ImageCount: plan.ImageCount,
	}
	// The input snapshot carries the options frozen by task preflight; the
	// frozen plan holds the same map and remains the fallback for an older
	// snapshot whose input copy is empty. Input values win on overlap.
	var options map[string]any
	if len(plan.Frozen.Options) > 0 || len(input.Options) > 0 {
		options = make(map[string]any, len(plan.Frozen.Options)+len(input.Options))
		for key, value := range plan.Frozen.Options {
			options[key] = value
		}
		for key, value := range input.Options {
			options[key] = value
		}
	}
	if err := applyGenerationOptions(&request, options); err != nil {
		return protocolapi.GenerationRequest{}, err
	}
	for _, ref := range input.References {
		media := protocolapi.MediaReference{ID: ref.ResourceID, Kind: ref.Kind, Role: ref.Role}
		if strings.TrimSpace(ref.ResourceID) != "" {
			resolved, err := r.assets.ResolveURL(ctx, lease.UserID, ref.ResourceID, "file")
			if err != nil {
				return protocolapi.GenerationRequest{}, err
			}
			media.URL = resolved.URL
		}
		request.Inputs = append(request.Inputs, media)
	}
	return request, nil
}

// applyGenerationOptions projects the frozen option snapshot onto the
// provider-neutral request. The structured keys images, videos, audios, extra,
// output, providerOptions and imageParameters use the exact JSON shape of
// protocolapi.GenerationRequest, so each value is decoded with the same field
// types the provider adapter consumes; a value of the wrong type is an error
// rather than a silently dropped option. The historical flat workbench
// options (ratio, generateAudio, watermark) stay supported, and flat audio
// keys are folded into their request homes so a tool declaring voice or format
// reaches provider/audio.
func applyGenerationOptions(request *protocolapi.GenerationRequest, options map[string]any) error {
	if len(options) == 0 {
		return nil
	}
	if value, ok := options["ratio"].(string); ok {
		request.AspectRatio = value
	} else if value, ok := options["aspectRatio"].(string); ok && request.AspectRatio == "" {
		request.AspectRatio = value
	}
	if value, ok := options["generateAudio"].(bool); ok {
		request.GenerateAudio = value
	}
	if value, ok := options["watermark"].(bool); ok {
		request.Watermark = value
	}
	if value, ok := options["quality"].(string); ok && strings.TrimSpace(value) != "" {
		request.Quality = value
	}
	if images, ok, err := decodeGenerationOption[[]protocolapi.MediaReference](options, "images"); err != nil {
		return err
	} else if ok {
		request.Images = images
	}
	if videos, ok, err := decodeGenerationOption[[]protocolapi.MediaReference](options, "videos"); err != nil {
		return err
	} else if ok {
		request.Videos = videos
	}
	if audios, ok, err := decodeGenerationOption[[]protocolapi.MediaReference](options, "audios"); err != nil {
		return err
	} else if ok {
		request.Audios = audios
	}
	if extra, ok, err := decodeGenerationOption[map[string]any](options, "extra"); err != nil {
		return err
	} else if ok {
		request.Extra = extra
	}
	if output, ok, err := decodeGenerationOption[protocolapi.OutputOptions](options, "output"); err != nil {
		return err
	} else if ok {
		request.Output = output
	}
	if providerOptions, ok, err := decodeGenerationOption[map[string]map[string]any](options, "providerOptions"); err != nil {
		return err
	} else if ok {
		request.ProviderOptions = providerOptions
	}
	if imageParameters, ok, err := decodeGenerationOption[map[string]any](options, "imageParameters"); err != nil {
		return err
	} else if ok {
		request.ImageParameters = imageParameters
	}
	// Flat audio options: a workbench tool declares parameter names without a
	// nested object, so voice/response_format live in Extra and format is the
	// Output.Format projection. An explicit nested value wins over the flat one.
	if voice, ok := options["voice"].(string); ok && strings.TrimSpace(voice) != "" {
		if request.Extra == nil {
			request.Extra = map[string]any{}
		}
		if _, exists := request.Extra["voice"]; !exists {
			request.Extra["voice"] = voice
		}
	}
	if format, ok := options["response_format"].(string); ok && strings.TrimSpace(format) != "" {
		if request.Extra == nil {
			request.Extra = map[string]any{}
		}
		if _, exists := request.Extra["response_format"]; !exists {
			request.Extra["response_format"] = format
		}
	}
	if format, ok := options["format"].(string); ok && strings.TrimSpace(format) != "" {
		if strings.TrimSpace(request.Output.Format) == "" {
			request.Output.Format = format
		}
	}
	return nil
}

// decodeGenerationOption converts one structured option through JSON into the
// request field's declared type. Absent and null values leave the field unset.
func decodeGenerationOption[T any](options map[string]any, key string) (T, bool, error) {
	var out T
	raw, ok := options[key]
	if !ok || raw == nil {
		return out, false, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return out, false, fmt.Errorf("generation option %q: %w", key, err)
	}
	if err := json.Unmarshal(encoded, &out); err != nil {
		return out, false, fmt.Errorf("generation option %q: %w", key, err)
	}
	return out, true, nil
}

// isDeclarativeAdapter reports the adapter's real execution fact: manifest
// adapters default to "declarative" while the built-in provider adapters
// declare "builtin". The capability itself is never used as a proxy for this
// fact, so a non-video declarative adapter reaches the state machine's 2.5s
// interval and single not-found miss limit.
func isDeclarativeAdapter(adapter protocolapi.Adapter) bool {
	return strings.EqualFold(strings.TrimSpace(adapter.Metadata().Execution), "declarative")
}

// pollAttemptKind classifies one upstream poll attempt for the polling state
// machine. Retryable failures observe an empty observation and wait for the
// next due time; not-found and malformed responses are counted by the state
// machine's limits; terminal failures fail the task immediately.
type pollAttemptKind uint8

const (
	// pollAttemptObservation is a parsed response fed to generation polling.
	pollAttemptObservation pollAttemptKind = iota
	// pollAttemptRetry is a retryable transport/timeout/unavailable/429/5xx
	// failure: the loop records an empty observation and waits again.
	pollAttemptRetry
	// pollAttemptNotFound is an upstream 404: the state machine's
	// MaxNotFoundMisses limit governs it (1 for non-video declarative).
	pollAttemptNotFound
	// pollAttemptMalformed is a 2xx response that did not parse: the state
	// machine's MaxMalformedResponses limit governs it.
	pollAttemptMalformed
	// pollAttemptTerminal is a non-retryable provider or protocol failure that
	// fails the task without waiting for the timeout.
	pollAttemptTerminal
)

// pollAttempt is the classified outcome of one poll attempt. err aborts the
// loop (lease lost or ctx cancelled), failureReason fails the task, and kind
// tells the loop which observation to feed the state machine.
type pollAttempt struct {
	kind          pollAttemptKind
	observation   generationapi.PollObservation
	result        *protocolapi.PollResult
	failureReason string
	err           error
}

// pollLoopOutcome is the terminal decision of runPollLoop: a non-empty
// failureReason fails the task, otherwise state/result carry the provider's
// terminal succeeded decision.
type pollLoopOutcome struct {
	state         generationapi.PollState
	result        *protocolapi.PollResult
	failureReason string
}

// maxPollAttempts bounds a polling loop even when a test clock never advances
// past the state timeout. The state timeout and per-class limits normally bind
// first.
const maxPollAttempts = 10000

func (r *WorkerRuntime) poll(ctx context.Context, lease taskapi.Lease, adapter protocolapi.Adapter,
	baseURL, channelID string, plan preparedPlan, request protocolapi.GenerationRequest, providerTaskID string,
	headers map[string]string, timeout time.Duration) error {
	state := r.startPollState(adapter, plan, providerTaskID, timeout)
	attempt := func(ctx context.Context) pollAttempt {
		// Keep the fenced lease alive while upstream work is in flight. A lost
		// epoch stops this worker immediately; a cancel request recorded after
		// provider acceptance is visible in the renewed lease and the poll
		// loop keeps observing until the provider reports a terminal fact.
		renewed, err := r.tasks.RenewClaimed(ctx, lease, r.lease)
		if err != nil {
			return pollAttempt{err: err}
		}
		lease = renewed
		return r.executePollAttempt(ctx, adapter, baseURL, channelID, lease.UserID, lease.TaskID,
			plan, request, providerTaskID, headers)
	}
	outcome, err := r.runPollLoop(ctx, state, attempt)
	if err != nil {
		return err
	}
	if outcome.failureReason != "" {
		return r.fail(ctx, lease, outcome.failureReason)
	}
	status := strings.ToLower(strings.TrimSpace(outcome.state.Status))
	switch status {
	case "succeeded":
		if outcome.result == nil || outcome.result.Result == nil {
			return r.failAfterProviderSuccess(ctx, lease, "provider returned success without a result", false)
		}
		return r.completeResult(ctx, lease, plan.Capability, outcome.result.Result, plan.Settle.taskUsage())
	case "failed", "cancelled", "canceled":
		return r.fail(ctx, lease, "provider reported the task as failed")
	default:
		return r.fail(ctx, lease, "provider poll reached a terminal state without a result")
	}
}

// startPollState builds the polling state from the adapter's real execution
// fact and the effective timeout cap. The capability string is passed as the
// state's own axis, never as a stand-in for declarative execution.
func (r *WorkerRuntime) startPollState(adapter protocolapi.Adapter, plan preparedPlan, providerTaskID string, executionTimeout time.Duration) generationapi.PollState {
	state := r.generation.StartPolling(plan.Capability, isDeclarativeAdapter(adapter), providerTaskID, r.now())
	state.Timeout = r.effectivePollTimeout(executionTimeout)
	return state
}

// runPollLoop drives poll attempts with the generation state machine. It waits
// for state.NextPollAt before every retry (the first attempt is due
// immediately), classifies each attempt into an observation, applies the
// state machine's timeout and per-class limits, and returns the terminal
// decision. A positive r.pollInterval overrides the state cadence for tests.
func (r *WorkerRuntime) runPollLoop(ctx context.Context, state generationapi.PollState, attempt func(context.Context) pollAttempt) (pollLoopOutcome, error) {
	for index := 0; index < maxPollAttempts; index++ {
		if err := ctx.Err(); err != nil {
			return pollLoopOutcome{}, err
		}
		if index > 0 {
			if err := r.waitForNextPoll(ctx, state); err != nil {
				return pollLoopOutcome{}, err
			}
		}
		if state.Timeout > 0 && !state.StartedAt.IsZero() && r.now().Sub(state.StartedAt) > state.Timeout {
			return pollLoopOutcome{failureReason: "provider polling timed out"}, nil
		}
		outcome := attempt(ctx)
		if outcome.err != nil {
			return pollLoopOutcome{}, outcome.err
		}
		if outcome.kind == pollAttemptTerminal {
			reason := strings.TrimSpace(outcome.failureReason)
			if reason == "" {
				reason = "provider polling failed"
			}
			return pollLoopOutcome{failureReason: reason}, nil
		}
		observation := outcome.observation
		switch outcome.kind {
		case pollAttemptRetry:
			observation = generationapi.PollObservation{}
		case pollAttemptNotFound:
			observation = generationapi.PollObservation{NotFound: true}
		case pollAttemptMalformed:
			observation = generationapi.PollObservation{Malformed: true}
		}
		next, err := r.generation.ObservePolling(state, observation, r.now())
		if err != nil {
			return pollLoopOutcome{failureReason: pollStateFailureReason(err)}, nil
		}
		state = next
		if outcome.kind == pollAttemptObservation && observation.Done {
			return pollLoopOutcome{state: state, result: outcome.result}, nil
		}
		if state.Done {
			return pollLoopOutcome{failureReason: "provider poll reached a terminal state without a result"}, nil
		}
	}
	return pollLoopOutcome{failureReason: "provider poll attempt limit exceeded"}, nil
}

// executePollAttempt performs one poll without touching the task lease: build
// the adapter request, execute it through the neutral transport, parse the
// response and classify any failure. It is the testable half of one poll
// attempt; poll wraps it with lease renewal.
func (r *WorkerRuntime) executePollAttempt(ctx context.Context, adapter protocolapi.Adapter, baseURL, channelID,
	userID, taskID string, plan preparedPlan, request protocolapi.GenerationRequest, providerTaskID string,
	headers map[string]string) pollAttempt {
	pollSpec, err := adapter.BuildPoll(ctx, protocolapi.PollContext{
		BaseURL: baseURL, Model: plan.Model, Request: request, TaskID: providerTaskID,
	})
	if err != nil {
		return pollAttempt{kind: pollAttemptTerminal, failureReason: "provider poll request is unsupported"}
	}
	started := time.Now()
	wire, execErr := r.provider.ExecuteProtocol(ctx, baseURL, pollSpec, headers)
	elapsed := time.Since(started).Milliseconds()
	recordCallLog(ctx, r.channels, channeladminapi.ApiCallLog{
		UserID: userID, TaskID: taskID, ChannelID: channelID,
		Capability: plan.Capability, Protocol: plan.Protocol, Model: plan.Model,
		Operation: "poll", Method: pollSpec.Method, EndpointPath: pollSpec.Path,
		ProviderRequestID: providerTaskID,
		Status: callLogStatus(execErr), HTTPStatus: wire.Status, LatencyMS: elapsed,
		ErrorSummary: callLogErrorSummary(execErr),
	})
	if execErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return pollAttempt{err: ctxErr}
		}
		return classifyPollExecFailure(wire, execErr)
	}
	polled, parseErr := adapter.ParsePoll(ctx, protocolapi.PollContext{TaskID: providerTaskID}, wire.Body)
	if parseErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return pollAttempt{err: ctxErr}
		}
		return pollAttempt{kind: pollAttemptMalformed}
	}
	status := strings.ToLower(strings.TrimSpace(string(polled.Status)))
	done := status == "succeeded" || status == "failed" || status == "cancelled" || status == "canceled"
	return pollAttempt{
		kind:        pollAttemptObservation,
		observation: generationapi.PollObservation{Done: done, Status: status},
		result:      &polled,
	}
}

// classifyPollExecFailure maps a failed poll execution to the polling state
// machine without parsing error text. The neutral transport returns the
// upstream status on wire.Status beside its error, so 404 becomes not-found
// and 408/429/5xx stay retryable; invalid requests and oversized responses are
// terminal. Non-HTTP transport failures use the outbound error's class:
// unavailable/rate-limited is retryable, a denied or invalid outbound request
// is terminal, and an unclassified network error stays retryable until the
// timeout or attempt limit.
func classifyPollExecFailure(wire providerapi.ExecuteResult, err error) pollAttempt {
	if errors.Is(err, providerapi.ErrInvalidRequest) {
		return pollAttempt{kind: pollAttemptTerminal, failureReason: "provider poll request was invalid"}
	}
	if errors.Is(err, providerapi.ErrResponseTooLarge) {
		return pollAttempt{kind: pollAttemptTerminal, failureReason: "provider poll response exceeded the size limit"}
	}
	if status := wire.Status; status != 0 && (status < http.StatusOK || status >= http.StatusMultipleChoices) {
		switch {
		case status == http.StatusNotFound:
			return pollAttempt{kind: pollAttemptNotFound}
		case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
			return pollAttempt{kind: pollAttemptRetry}
		default:
			return pollAttempt{kind: pollAttemptTerminal, failureReason: "provider poll failed with upstream status " + strconv.Itoa(status)}
		}
	}
	if classified, ok := errclass.Classify(err); ok {
		if classified.Class.RetryableClass() {
			return pollAttempt{kind: pollAttemptRetry}
		}
		return pollAttempt{kind: pollAttemptTerminal, failureReason: "provider poll transport failed: " + classified.Code}
	}
	return pollAttempt{kind: pollAttemptRetry}
}

// pollStateFailureReason names the state-machine limit that ended polling.
func pollStateFailureReason(err error) string {
	switch {
	case errors.Is(err, generationapi.ErrPollTimeout):
		return "provider polling timed out"
	case errors.Is(err, generationapi.ErrPollMalformed):
		return "provider polling returned malformed responses repeatedly"
	case errors.Is(err, generationapi.ErrPollNotFound):
		return "provider polling did not find the task repeatedly"
	default:
		return "provider polling failed"
	}
}

// waitForNextPoll waits until the state machine's next due time. A positive
// pollInterval is an explicit test override that replaces the state cadence;
// the zero value (production) follows state.NextPollAt, which StartPolling
// derived from the adapter's real declarative execution fact. The wait never
// outlives the poll timeout.
func (r *WorkerRuntime) waitForNextPoll(ctx context.Context, state generationapi.PollState) error {
	now := r.now()
	wait := r.pollInterval
	if wait <= 0 {
		wait = state.Interval
		if !state.NextPollAt.IsZero() {
			wait = state.NextPollAt.Sub(now)
		}
	}
	if wait < 0 {
		wait = 0
	}
	if state.Timeout > 0 && !state.StartedAt.IsZero() {
		if remaining := state.StartedAt.Add(state.Timeout).Sub(now); remaining < wait {
			wait = remaining
		}
	}
	return waitContext(ctx, wait)
}

// effectivePollTimeout caps polling at both the task execution timeout and the
// configured PollTimeout. The effective timeout is always positive and never
// exceeds either positive limit.
func (r *WorkerRuntime) effectivePollTimeout(executionTimeout time.Duration) time.Duration {
	if executionTimeout <= 0 {
		executionTimeout = generationapi.DefaultPollTimeout
	}
	if r.pollTimeout > 0 && r.pollTimeout < executionTimeout {
		return r.pollTimeout
	}
	return executionTimeout
}

func waitContext(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *WorkerRuntime) fail(ctx context.Context, lease taskapi.Lease, reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "task execution failed"
	}
	return r.tasks.FailClaimed(ctx, lease, "failed", r.interceptReason(ctx, reason))
}

// failAfterProviderSuccess records a failure that happened after the upstream
// call already reported success. The two incident facts keep billing's refund
// rule from treating a failed status alone as proof the work is refundable.
func (r *WorkerRuntime) failAfterProviderSuccess(ctx context.Context, lease taskapi.Lease, reason string, persistenceFailed bool) error {
	if strings.TrimSpace(reason) == "" {
		reason = "task execution failed after provider success"
	}
	return r.tasks.FailClaimedWithEvidence(ctx, lease, taskapi.Completion{
		Status: "failed", Error: r.interceptReason(ctx, reason), ProviderSucceeded: true, ResultPersistenceFailed: persistenceFailed,
	})
}

// cancel stores the terminal canceled state after a durable cancel request.
// Billing stays authoritative for any refund: Task never touches the order.
func (r *WorkerRuntime) cancel(ctx context.Context, lease taskapi.Lease, reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "canceled by owner"
	}
	return r.tasks.FailClaimed(ctx, lease, "canceled", reason)
}

func (r *WorkerRuntime) completeResult(ctx context.Context, lease taskapi.Lease, capability string, result *protocolapi.Result, usage taskapi.Usage) error {
	// Text-capable protocols return their structured answer as Text, not as a
	// media reference. Preserve it as a JSON envelope so the task result stays
	// valid JSON for every consumer (text steps read the text member).
	if strings.EqualFold(strings.TrimSpace(capability), "text") {
		if result == nil || strings.TrimSpace(result.Text) == "" {
			return r.failAfterProviderSuccess(ctx, lease, "provider returned no text output", false)
		}
		encoded, err := json.Marshal(struct {
			Text      string `json:"text"`
			Reasoning string `json:"reasoning,omitempty"`
		}{Text: result.Text, Reasoning: result.Reasoning})
		if err != nil {
			return r.failAfterProviderSuccess(ctx, lease, "provider text result snapshot encode failed", true)
		}
		return r.tasks.CompleteClaimed(ctx, lease, taskapi.Completion{
			Status: "succeeded", ResultJSON: string(encoded), Usage: usage,
		})
	}
	resources, outputs, err := r.persistMedia(ctx, lease, result)
	if err != nil {
		return r.failAfterProviderSuccess(ctx, lease, "provider result could not be stored as assets", true)
	}
	if len(outputs) == 0 {
		return r.failAfterProviderSuccess(ctx, lease, "provider returned no media output", false)
	}
	encoded, err := json.Marshal(struct {
		Outputs   []protocolapi.MediaReference `json:"outputs"`
		Resources []taskapi.Resource           `json:"resources"`
	}{Outputs: outputs, Resources: resources})
	if err != nil {
		return r.failAfterProviderSuccess(ctx, lease, "provider result snapshot encode failed", true)
	}
	return r.tasks.CompleteClaimed(ctx, lease, taskapi.Completion{
		Status: "succeeded", ResultJSON: string(encoded), Resources: resources,
		Usage: usage,
	})
}

func (r *WorkerRuntime) persistMedia(ctx context.Context, lease taskapi.Lease, result *protocolapi.Result) ([]taskapi.Resource, []protocolapi.MediaReference, error) {
	type item struct {
		kind  string
		media protocolapi.MediaReference
	}
	items := make([]item, 0)
	for _, media := range result.Images {
		items = append(items, item{kind: "image", media: media})
	}
	for _, media := range result.Videos {
		items = append(items, item{kind: "video", media: media})
	}
	for _, media := range result.Audios {
		items = append(items, item{kind: "audio", media: media})
	}
	resources := make([]taskapi.Resource, 0, len(items))
	outputs := make([]protocolapi.MediaReference, 0, len(items))
	for index, entry := range items {
		body, extension, err := r.mediaBytes(ctx, entry.media)
		if err != nil || len(body) == 0 {
			return nil, nil, fmt.Errorf("media %d download failed: %w", index, err)
		}
		objectKey := "task-results/" + lease.TaskID + "/" + strconv.Itoa(index) + extension
		resource, err := r.assets.PutBytes(ctx, assetsapi.UploadRequest{
			UserID: lease.UserID, UploadKey: "task-result:" + lease.TaskID + ":" + strconv.Itoa(index),
			TotalSize: int64(len(body)), ObjectKey: objectKey, Kind: entry.kind,
		}, body)
		if err != nil {
			return nil, nil, err
		}
		resources = append(resources, taskapi.Resource{ID: resource.ID, Kind: entry.kind, Role: "output",
			Name: "output-" + strconv.Itoa(index) + extension})
		output := entry.media
		outputs = append(outputs, output)
	}
	return resources, outputs, nil
}

func (r *WorkerRuntime) mediaBytes(ctx context.Context, media protocolapi.MediaReference) ([]byte, string, error) {
	if strings.HasPrefix(media.DataURL, "data:") {
		meta, payload, ok := strings.Cut(strings.TrimPrefix(media.DataURL, "data:"), ",")
		if !ok {
			return nil, "", errors.New("malformed data URL")
		}
		body, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, "", err
		}
		mime, _, _ := strings.Cut(meta, ";")
		return body, extensionFor(mime, "", media.Kind), nil
	}
	if strings.TrimSpace(media.URL) == "" {
		return nil, "", errors.New("media has neither URL nor data")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, media.URL, nil)
	if err != nil {
		return nil, "", err
	}
	response, err := r.outbound.Do(ctx, request)
	if err != nil {
		return nil, "", err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, "", fmt.Errorf("media download status %d", response.Status)
	}
	mime := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	return response.Body, extensionFor(mime, media.URL, media.Kind), nil
}

func extensionFor(mime, rawURL, kind string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.Contains(mime, "png"):
		return ".png"
	case strings.Contains(mime, "jpeg") || strings.Contains(mime, "jpg"):
		return ".jpg"
	case strings.Contains(mime, "webp"):
		return ".webp"
	case strings.Contains(mime, "mp4") || strings.Contains(mime, "video"):
		return ".mp4"
	case strings.Contains(mime, "mpeg") || strings.Contains(mime, "mp3") || strings.Contains(mime, "audio"):
		return ".mp3"
	}
	ext := strings.ToLower(path.Ext(rawURL))
	if len(ext) > 1 && len(ext) <= 6 {
		return ext
	}
	switch kind {
	case "video":
		return ".mp4"
	case "audio":
		return ".mp3"
	default:
		return ".bin"
	}
}

// ProcessRefunds asks billing for due auto-refund candidates and applies each
// through the same guarded refund transition. Running it twice never over-refunds.
func (r *WorkerRuntime) ProcessRefunds(ctx context.Context) (int, error) {
	result, err := r.billing.ScanRefunds(ctx, r.now().UTC())
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, candidate := range result.Candidates {
		err := r.billing.ApplyRefund(ctx, billingrefund.Request{
			OrderID: candidate.OrderID, Microcredits: candidate.Microcredits,
			ActorUserID: autoRefundActor, Reason: autoRefundReason,
		})
		if err != nil {
			return applied, err
		}
		applied++
	}
	return applied, nil
}
