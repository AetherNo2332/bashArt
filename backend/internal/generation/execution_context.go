package generation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

var ErrExecutionUnavailable = errors.New("generation execution unavailable")

// ExecutionMetadata contains request facts, never an application service.
// Task is the execution snapshot used by recovery; callbacks stay in Effects.
type ExecutionMetadata struct {
	UserID, TaskID, TraceID, RequestID, BillingOrderID             string
	BillingMode, Capability, Operation, ChannelID, ProxyURL, Model string
	RequestKind, ProviderRequestID, SubmissionKey                  string
	VideoSeconds, ConcurrencyLimit                                 int
	Task                                                           *model.Task
}

// RequestObservation keeps the original error chain and response bytes intact.
type RequestObservation struct {
	Request    *http.Request
	StartedAt  time.Time
	StatusCode int
	Body       []byte
	Err        error
}

// TransportEffects supplies policy and external effects to the HTTP capability.
// Implementations belong to the composition root, not the transport package.
type TransportEffects interface {
	ResponseLimit(context.Context) (int64, error)
	CircuitOpen(context.Context, string) (bool, error)
	AcquireChannelSlot(context.Context, string, string, time.Duration) (func(), int, error)
	RecordChannelResult(context.Context, string, bool) error
	RecordRequest(context.Context, ExecutionMetadata, RequestObservation)
}

type LifecycleEffects interface {
	RecordProviderTask(context.Context, string, time.Time) error
	RecordTerminalFailure(context.Context, TerminalError)
	NotifyPoll(context.Context, string, error)
}

// Effects contains only execution-scoped ports. Recovery returns a wire result;
// generation.Input itself never passes through JSON, preserving private callbacks.
type Effects struct {
	Engine       *Engine
	HTTP         Transport
	Transport    TransportEffects
	Lifecycle    LifecycleEffects
	RecoverMedia func(context.Context, Config, string, json.RawMessage) (json.RawMessage, bool, error)
	// SuppressTransportEffects is reserved for the independent Ark control plane.
	SuppressTransportEffects bool
}

type executionContextKey struct{}
type executionContext struct {
	Metadata ExecutionMetadata
	Effects  Effects
}

func WithExecution(ctx context.Context, metadata ExecutionMetadata, effects Effects) context.Context {
	return context.WithValue(ctx, executionContextKey{}, executionContext{metadata, effects})
}

func ExecutionFromContext(ctx context.Context) (ExecutionMetadata, Effects, bool) {
	if ctx == nil {
		return ExecutionMetadata{}, Effects{}, false
	}
	value, ok := ctx.Value(executionContextKey{}).(executionContext)
	return value.Metadata, value.Effects, ok
}

func WithExecutionMetadata(ctx context.Context, metadata ExecutionMetadata) context.Context {
	_, effects, _ := ExecutionFromContext(ctx)
	return WithExecution(ctx, metadata, effects)
}

func WithoutExecutionEffects(ctx context.Context) context.Context {
	return WithExecution(ctx, ExecutionMetadata{}, Effects{SuppressTransportEffects: true})
}

func ExecutionRequestKind(ctx context.Context) string {
	metadata, _, _ := ExecutionFromContext(ctx)
	if kind := strings.TrimSpace(metadata.RequestKind); kind != "" {
		return kind
	}
	return RequestKindFromContext(ctx)
}

func ExecutionProviderRequestID(ctx context.Context) string {
	if id := ResumedProviderRequestIDFromContext(ctx); id != "" {
		return id
	}
	metadata, _, _ := ExecutionFromContext(ctx)
	return strings.TrimSpace(metadata.ProviderRequestID)
}

func WithExecutionRequestKind(ctx context.Context, kind string) context.Context {
	ctx = WithRequestKind(ctx, kind)
	metadata, effects, ok := ExecutionFromContext(ctx)
	if !ok {
		return ctx
	}
	metadata.RequestKind = kind
	return WithExecution(ctx, metadata, effects)
}
