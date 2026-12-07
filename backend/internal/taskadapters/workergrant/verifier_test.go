package workergrant

import (
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/task"
)

func testSigner(t *testing.T, now time.Time) *worker.TaskGrantSigner {
	t.Helper()
	signer, err := worker.NewTaskGrantSigner(worker.TaskGrantSignerOptions{
		SigningKey: []byte(strings.Repeat("g", 48)),
		Policy: worker.TaskGrantPolicy{
			WorkerID: "worker-1", Consumers: []string{"canvas", " drama "}, TTL: time.Minute,
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return signer
}

func TestVerifierConvertsIdentityGrantToTaskConsumers(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	signer := testSigner(t, now)
	verifier, err := NewVerifier(signer)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.WorkerGrantToken(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	grant, err := verifier.VerifyTaskWorkerGrant(token, now)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if grant.WorkerID != "worker-1" {
		t.Fatalf("worker = %q", grant.WorkerID)
	}
	if len(grant.Consumers) != 2 || grant.Consumers[0] != task.ConsumerKind("canvas") || grant.Consumers[1] != task.ConsumerKind("drama") {
		t.Fatalf("consumers = %#v", grant.Consumers)
	}
}

func TestVerifierFailsClosed(t *testing.T) {
	if _, err := NewVerifier(nil); !errors.Is(err, ErrVerifierUnavailable) {
		t.Fatalf("nil signer error = %v", err)
	}
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	signer := testSigner(t, now)
	verifier, err := NewVerifier(signer)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.WorkerGrantToken(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.VerifyTaskWorkerGrant(token+"x", now); err == nil {
		t.Fatal("tampered token must not verify")
	}
	if _, err := verifier.VerifyTaskWorkerGrant(token, now.Add(2*time.Minute)); err == nil {
		t.Fatal("expired token must not verify")
	}
	var nilVerifier *Verifier
	if _, err := nilVerifier.VerifyTaskWorkerGrant(token, now); !errors.Is(err, task.ErrWorkerGrantRequired) {
		t.Fatalf("nil verifier error = %v", err)
	}
}
