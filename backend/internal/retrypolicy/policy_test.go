package retrypolicy

import (
	"testing"
	"time"
)

func TestDecideDispositions(t *testing.T) {
	tests := []struct {
		name      string
		operation Operation
		facts     Facts
		want      Disposition
		retryable bool
	}{
		{name: "unknown terminal", operation: OperationRead, facts: Facts{}, want: Terminal},
		{name: "submit not written", operation: OperationSubmit, facts: Facts{TransportFailure: true}, want: NotSubmitted, retryable: true},
		{name: "submit timeout before write", operation: OperationSubmit, facts: Facts{Timeout: true}, want: NotSubmitted, retryable: true},
		{name: "submit written no response", operation: OperationSubmit, facts: Facts{RequestWritten: true, TransportFailure: true}, want: RetryableUncertain},
		{name: "submit upstream may accept", operation: OperationSubmit, facts: Facts{StatusCode: 429, UpstreamMayHaveAccepted: true}, want: RetryableUncertain},
		{name: "submit idempotent 5xx", operation: OperationSubmit, facts: Facts{StatusCode: 503, IdempotencyKey: true}, want: Retryable, retryable: true},
		{name: "submit non-idempotent 5xx", operation: OperationSubmit, facts: Facts{StatusCode: 503}, want: Terminal},
		{name: "submit rejected", operation: OperationSubmit, facts: Facts{StatusCode: 400, UpstreamRejected: true}, want: Terminal},
		{name: "read timeout", operation: OperationRead, facts: Facts{Timeout: true}, want: Retryable, retryable: true},
		{name: "read 429", operation: OperationRead, facts: Facts{StatusCode: 429}, want: Retryable, retryable: true},
		{name: "read 400", operation: OperationRead, facts: Facts{StatusCode: 400}, want: Terminal},
		{name: "idempotent write 408", operation: OperationIdempotentWrite, facts: Facts{StatusCode: 408}, want: Retryable, retryable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Decide(tt.operation, tt.facts)
			if got.Disposition != tt.want || got.Retryable != tt.retryable {
				t.Fatalf("Decide() = %+v, want disposition=%s retryable=%t", got, tt.want, tt.retryable)
			}
			if got.Disposition != NotSubmitted && got.Disposition != Retryable && got.Retryable {
				t.Fatalf("non-retryable disposition %s marked retryable", got.Disposition)
			}
		})
	}
}

func TestDecidePreservesRetryAfter(t *testing.T) {
	got := Decide(OperationRead, Facts{StatusCode: 429, RetryAfter: 3 * time.Second})
	if got.RetryAfter != 3*time.Second {
		t.Fatalf("RetryAfter = %v, want 3s", got.RetryAfter)
	}
	got = Decide(OperationRead, Facts{RetryAfter: -time.Second})
	if got.RetryAfter != 0 {
		t.Fatalf("negative RetryAfter = %v, want 0", got.RetryAfter)
	}
}
