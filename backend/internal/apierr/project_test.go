package apierr

import (
	"errors"
	"net/http"
	"testing"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/retrypolicy"
)

func TestProjectAppError(t *testing.T) {
	err := kernel.RateLimited("慢一点")
	err.Details = map[string]any{"retryAfter": 1}
	got := Project(err)
	if got.Status != http.StatusTooManyRequests || got.Code != kernel.CodeRateLimited ||
		got.Reason != string(kernel.ReasonRateLimited) || !got.Retryable ||
		got.RetryDisposition != retrypolicy.Retryable || got.Surface != SurfaceHTTP {
		t.Fatalf("projection = %+v", got)
	}
	if got.Details["retryAfter"] != 1 {
		t.Fatalf("details lost: %+v", got.Details)
	}
}

func TestProjectModelErrorDetails(t *testing.T) {
	err := kernel.NewAppError(http.StatusBadRequest, "模型错误")
	err.Reason = "model_capability_not_supported"
	got := ProjectWithDetails(err, map[string]any{"model": "x"})
	if got.Status != http.StatusBadRequest || got.Details["model"] != "x" {
		t.Fatalf("projection = %+v", got)
	}
}

func TestProjectUnknownErrorIsTerminal(t *testing.T) {
	got := Project(errors.New("database password=secret"))
	if got.Status != http.StatusInternalServerError || got.Reason != "internal" ||
		got.Retryable || got.RetryDisposition != retrypolicy.Terminal {
		t.Fatalf("projection = %+v", got)
	}
	if got.Message != "" {
		t.Fatalf("unknown error leaked message %q", got.Message)
	}
}

func TestProjectPlatformError(t *testing.T) {
	err := cp.NewError(cp.CodeActiveTaskLimit, "任务太多")
	err.TaskID = "task-1"
	err.RequestID = "req-1"
	got := Project(err)
	if got.Status != http.StatusTooManyRequests || got.Reason != string(cp.CodeActiveTaskLimit) ||
		!got.Retryable || got.RetryDisposition != retrypolicy.Retryable {
		t.Fatalf("projection = %+v", got)
	}
	if got.Details["taskId"] != "task-1" || got.Details["requestId"] != "req-1" {
		t.Fatalf("details = %+v", got.Details)
	}
}

func TestProjectDecisionUncertainIsNotRetryable(t *testing.T) {
	err := kernel.NewAppError(http.StatusServiceUnavailable, "上游可能已接单")
	got := ProjectWithDecision(err, retrypolicy.Decision{
		Disposition: retrypolicy.RetryableUncertain,
		RetryAfter:  3 * time.Second,
	})
	if got.Retryable || got.RetryDisposition != retrypolicy.RetryableUncertain || got.RetryAfter != 3*time.Second {
		t.Fatalf("projection = %+v", got)
	}
}

func TestCanvasProjection(t *testing.T) {
	got := CanvasProjection(http.StatusConflict, http.StatusConflict, "revision_conflict", "画布已变化", map[string]any{"field": "node:1"}, retrypolicy.Decision{Disposition: retrypolicy.Terminal})
	if got.Surface != SurfaceCanvas || got.Reason != "revision_conflict" || got.Retryable || got.Details["field"] != "node:1" {
		t.Fatalf("projection = %+v", got)
	}
}

func TestAgentProjection(t *testing.T) {
	got := AgentProjection("model_stream_stalled", "模型流中断", retrypolicy.Decision{Disposition: retrypolicy.Retryable, Retryable: true}, nil)
	if got.Surface != SurfaceAgent || !got.Retryable || got.RetryDisposition != retrypolicy.Retryable {
		t.Fatalf("projection = %+v", got)
	}
}
