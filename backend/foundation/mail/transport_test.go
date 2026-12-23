package mail

import (
	"errors"
	"fmt"
	"testing"
)

func TestSendError_CarriesStageAndKeepsTheCauseChain(t *testing.T) {
	cause := errors.New("smtp: 535")
	err := &SendError{Stage: StageAuth, Err: fmt.Errorf("infra.smtp: AUTH: %w", cause)}
	if got := StageOf(err); got != StageAuth {
		t.Fatalf("StageOf = %q, want %q", got, StageAuth)
	}
	if !errors.Is(err, cause) {
		t.Fatal("StageOf error lost its cause chain")
	}
	if got := err.Error(); got != "infra.smtp: AUTH: smtp: 535" {
		t.Fatalf("Error() = %q, want the underlying message", got)
	}
	wrapped := fmt.Errorf("outer: %w", err)
	if got := StageOf(wrapped); got != StageAuth {
		t.Fatalf("StageOf wrapped = %q, want %q", got, StageAuth)
	}
	if got := StageOf(cause); got != "" {
		t.Fatalf("StageOf(plain error) = %q, want empty", got)
	}
	if got := StageOf(nil); got != "" {
		t.Fatalf("StageOf(nil) = %q, want empty", got)
	}
}

func TestSendError_NilReceiverIsSafe(t *testing.T) {
	var err *SendError
	if got := err.Error(); got != "" {
		t.Fatalf("nil Error() = %q", got)
	}
	if err.Unwrap() != nil {
		t.Fatal("nil Unwrap returned an error")
	}
}
