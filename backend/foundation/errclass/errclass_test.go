package errclass

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestHTTPStatus_IsStable(t *testing.T) {
	cases := []struct {
		class Class
		want  int
	}{
		{ClassInvalid, 400},
		{ClassUnauthenticated, 401},
		{ClassDenied, 403},
		{ClassNotFound, 404},
		{ClassConflict, 409},
		{ClassQuotaExceeded, 402},
		{ClassRateLimited, 429},
		{ClassUnavailable, 503},
		{ClassInternal, 500},
		{Class(200), 500},
	}
	for _, tc := range cases {
		if got := tc.class.HTTPStatus(); got != tc.want {
			t.Errorf("%s: HTTPStatus = %d, want %d", tc.class, got, tc.want)
		}
	}
	if http.StatusOK == ClassInvalid.HTTPStatus() {
		t.Fatal("invalid must never map to 200")
	}
}

func TestClassify_WalksWrapChain(t *testing.T) {
	base := Wrap(ClassConflict, "audit.duplicate", "already recorded", nil)
	wrapped := fmt.Errorf("journal: %w", base)
	if got := ClassOf(wrapped); got != ClassConflict {
		t.Fatalf("ClassOf = %s, want conflict", got)
	}
	if got := Code(wrapped); got != "audit.duplicate" {
		t.Fatalf("Code = %q", got)
	}
	if !Is(wrapped, ClassConflict) {
		t.Fatal("Is(conflict) = false")
	}
	if Is(wrapped, ClassDenied) {
		t.Fatal("Is(denied) = true")
	}
}

func TestClassify_UnclassifiedIsInternal(t *testing.T) {
	err := errors.New("boom")
	if ClassOf(err) != ClassInternal {
		t.Fatalf("ClassOf = %s", ClassOf(err))
	}
	if Code(err) != "" {
		t.Fatalf("Code = %q", Code(err))
	}
	if IsRetryable(err) {
		t.Fatal("unclassified errors must not be retryable")
	}
	if ClassOf(nil) != ClassInternal {
		t.Fatal("nil must default to internal")
	}
}

func TestWrap_PreservesCauseAndRetry(t *testing.T) {
	cause := errors.New("dial timeout")
	err := Wrap(ClassUnavailable, "outbound.timeout", "upstream timed out", cause)
	if !errors.Is(err, cause) {
		t.Fatal("cause is not unwrap-able")
	}
	if !IsRetryable(err) {
		t.Fatal("unavailable must be retryable")
	}
	if IsRetryable(NewError(ClassDenied, "denied", "no")) {
		t.Fatal("denied must not be retryable")
	}
	if got := err.Error(); got == "" {
		t.Fatal("empty message")
	}
}
