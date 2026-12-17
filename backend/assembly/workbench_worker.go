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
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/billing"
	billingrefund "bashart/backend/capability/billing/refund"
	"bashart/backend/capability/channeladmin"
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/outbound"
)

// WorkerRuntime is the W1 worker use case: claim, fence, call the provider,
// materialize results into assets, settle exactly, or leave a failed task for
// billing's 40 minute auto-refund scan.
type WorkerRuntime struct {
	tasks        *task.Module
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
	pollInterval time.Duration
	pollTimeout  time.Duration
	policy       workerPolicy
	// Report receives loop-level failures. Reconciliation/refund failures are
	// reported here instead of being dropped; the next tick retries them.
	Report func(error)
}

// workerPolicy is the narrow policy reader the worker validates its task
// execution limits through.
type workerPolicy interface {
	Limit(ctx context.Context, key string) (int64, error)
}

// Run loops claiming tasks and applying due refunds until ctx is cancelled.
func (r *WorkerRuntime) Run(ctx context.Context, idle time.Duration) {
	if idle <= 0 {
		idle = 500 * time.Millisecond
	}
	for {
		if ctx.Err() != nil {
			return
		}
		processed, err := r.RunOnce(ctx)
		if err != nil {
			processed = false
			if ctx.Err() == nil {
				r.report(fmt.Errorf("worker execute: %w", err))
			}
		}
		if _, err := r.ProcessRefunds(ctx); err != nil && ctx.Err() == nil {
			r.report(fmt.Errorf("worker refunds: %w", err))
		}
		if _, err := r.tasks.DeliverPending(ctx, r.workerID, 20); err != nil && ctx.Err() == nil {
			r.report(fmt.Errorf("worker deliveries: %w", err))
		}
		if processed {
			continue
		}
		timer := time.NewTimer(idle)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (r *WorkerRuntime) report(err error) {
	if err != nil && r.Report != nil {
		r.Report(err)
	}
}

// RunOnce claims at most one task, fences it before any provider call, executes
// it, and returns processed=true when a task was claimed.
func (r *WorkerRuntime) RunOnce(ctx context.Context) (bool, error) {
	if r.policy == nil {
		return false, errors.New("worker: task policy is not wired")
	}
	timeoutSeconds, err := r.policy.Limit(ctx, policysettingsapi.KeyTaskExecutionTimeoutSeconds)
	if err != nil {
		return false, fmt.Errorf("worker: task execution timeout setting: %w", err)
	}
	if timeoutSeconds <= 0 {
		return false, errors.New("worker: task execution timeout setting must be positive")
	}
	maxConcurrency, err := r.policy.Limit(ctx, policysettingsapi.KeyTaskMaxConcurrency)
	if err != nil {
		return false, fmt.Errorf("worker: task max concurrency setting: %w", err)
	}
	if maxConcurrency < 1 {
		return false, errors.New("worker: task max concurrency setting must be at least 1")
	}
	executionTimeout := time.Duration(timeoutSeconds) * time.Second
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
		return true, r.fail(ctx, lease, "referenced media could not be resolved")
	}
	providerTaskID := strings.TrimSpace(rule.ProviderRequestID)
	if providerTaskID == "" {
		createSpec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{
			BaseURL: credentials.BaseURL, Request: genRequest,
		})
		if err != nil {
			return true, r.fail(ctx, lease, "provider create request is unsupported")
		}
		wire, err := r.provider.ExecuteProtocol(ctx, credentials.BaseURL, createSpec, extraHeaders)
		if err != nil {
			return true, r.fail(ctx, lease, "provider create request failed")
		}
		created, err := parseCreate(ctx, adapter, genRequest, wire.Body)
		if err != nil {
			return true, r.fail(ctx, lease, "provider create response was invalid")
		}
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
	return true, r.poll(ctx, lease, adapter, credentials.BaseURL, plan, genRequest, providerTaskID, extraHeaders, executionTimeout)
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
	if value, ok := input.Options["ratio"].(string); ok {
		request.AspectRatio = value
	}
	if value, ok := input.Options["generateAudio"].(bool); ok {
		request.GenerateAudio = value
	}
	if value, ok := input.Options["watermark"].(bool); ok {
		request.Watermark = value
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

func (r *WorkerRuntime) poll(ctx context.Context, lease taskapi.Lease, adapter protocolapi.Adapter,
	baseURL string, plan preparedPlan, request protocolapi.GenerationRequest, providerTaskID string,
	headers map[string]string, timeout time.Duration) error {
	state := r.generation.StartPolling(plan.Capability, plan.Capability == "video", providerTaskID, r.now())
	state.Timeout = timeout
	for attempt := 0; attempt < 10000; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Keep the fenced lease alive while upstream work is in flight. A lost
		// epoch stops this worker immediately; a cancel request recorded after
		// provider acceptance is visible in the renewed lease and the poll
		// loop keeps observing until the provider reports a terminal fact.
		renewed, err := r.tasks.RenewClaimed(ctx, lease, r.lease)
		if err != nil {
			return err
		}
		lease = renewed
		pollSpec, err := adapter.BuildPoll(ctx, protocolapi.PollContext{
			BaseURL: baseURL, Model: plan.Model, Request: request, TaskID: providerTaskID,
		})
		if err != nil {
			return r.fail(ctx, lease, "provider poll request is unsupported")
		}
		wire, err := r.provider.ExecuteProtocol(ctx, baseURL, pollSpec, headers)
		var polled protocolapi.PollResult
		if err == nil {
			polled, err = adapter.ParsePoll(ctx, protocolapi.PollContext{TaskID: providerTaskID}, wire.Body)
		}
		if err != nil {
			var obsErr error
			state, obsErr = r.generation.ObservePolling(state, generationapi.PollObservation{Malformed: true}, r.now())
			if obsErr != nil {
				return r.fail(ctx, lease, "provider polling failed repeatedly")
			}
			if waitErr := waitContext(ctx, r.pollInterval); waitErr != nil {
				return waitErr
			}
			continue
		}
		status := strings.ToLower(string(polled.Status))
		done := status == "succeeded" || status == "failed" || status == "cancelled" || status == "canceled"
		state, obsErr := r.generation.ObservePolling(state, generationapi.PollObservation{Done: done, Status: status}, r.now())
		if obsErr != nil {
			return r.fail(ctx, lease, "provider polling timed out or failed repeatedly")
		}
		switch status {
		case "succeeded":
			if polled.Result == nil {
				return r.failAfterProviderSuccess(ctx, lease, "provider returned success without a result", false)
			}
			return r.completeResult(ctx, lease, plan.Capability, polled.Result, plan.Settle.taskUsage())
		case "failed", "cancelled", "canceled":
			return r.fail(ctx, lease, "provider reported the task as failed")
		}
		if state.Done {
			return r.fail(ctx, lease, "provider poll reached a terminal state without a result")
		}
		if waitErr := waitContext(ctx, r.pollInterval); waitErr != nil {
			return waitErr
		}
	}
	return r.fail(ctx, lease, "provider poll attempt limit exceeded")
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
	return r.tasks.FailClaimed(ctx, lease, "failed", reason)
}

// failAfterProviderSuccess records a failure that happened after the upstream
// call already reported success. The two incident facts keep billing's refund
// rule from treating a failed status alone as proof the work is refundable.
func (r *WorkerRuntime) failAfterProviderSuccess(ctx context.Context, lease taskapi.Lease, reason string, persistenceFailed bool) error {
	if strings.TrimSpace(reason) == "" {
		reason = "task execution failed after provider success"
	}
	return r.tasks.FailClaimedWithEvidence(ctx, lease, taskapi.Completion{
		Status: "failed", Error: reason, ProviderSucceeded: true, ResultPersistenceFailed: persistenceFailed,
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
	// valid JSON for every consumer (Critique steps read the text member).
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
