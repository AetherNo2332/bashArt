package handler

import (
	"fmt"
	"testing"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/retrypolicy"
)

func TestFailServicePreservesPlatformRejections(t *testing.T) {
	for _, code := range []cp.ErrorCode{cp.CodeInsufficientCredits, cp.CodeIdempotencyConflict, cp.CodeModelUnavailable} {
		t.Run(string(code), func(t *testing.T) {
			recorder, ctx := responseTestContext()
			err := cp.NewError(code, "平台拒绝请求")
			failService(ctx, fmt.Errorf("workbench: %w", err))
			body := decodeFailureEnvelope(t, recorder)
			if recorder.Code != err.HTTPStatus() || body.Reason != string(code) || body.Msg != err.Message {
				t.Fatalf("status=%d body=%+v", recorder.Code, body)
			}
			wantDisposition := retrypolicy.Terminal
			if err.Retryable {
				wantDisposition = retrypolicy.Retryable
			}
			if body.ReasonSurface != "http" || body.RetryDisposition != string(wantDisposition) || body.Retryable == nil || *body.Retryable != err.Retryable {
				t.Fatalf("platform retry projection: %+v", body)
			}
		})
	}
}

func TestFailPlatformTopLevelRetryableMatchesDetails(t *testing.T) {
	recorder, ctx := responseTestContext()
	err := cp.NewError(cp.CodeActiveTaskLimit, "任务太多")
	failPlatform(ctx, err)

	body := decodeFailureEnvelope(t, recorder)
	if body.Retryable == nil || !*body.Retryable || body.RetryDisposition != string(retrypolicy.Retryable) {
		t.Fatalf("top-level retry projection: %+v", body)
	}
	if body.Details["retryable"] != *body.Retryable {
		t.Fatalf("details.retryable drifted from top-level: %+v", body)
	}
}
