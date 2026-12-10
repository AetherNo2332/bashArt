package worker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// taskGrantSignerFixture builds a signer over an explicit clock so refresh and
// expiry windows are deterministic.
func taskGrantSignerFixture(t *testing.T, now *time.Time, options TaskGrantSignerOptions) *TaskGrantSigner {
	t.Helper()
	if options.SigningKey == nil {
		options.SigningKey = []byte(strings.Repeat("s", 48))
	}
	if options.Policy.WorkerID == "" {
		options.Policy.WorkerID = "worker-1"
	}
	if len(options.Policy.Consumers) == 0 {
		options.Policy.Consumers = []string{"canvas", "drama"}
	}
	if options.Policy.TTL == 0 {
		options.Policy.TTL = time.Minute
	}
	options.Now = func() time.Time { return *now }
	signer, err := NewTaskGrantSigner(options)
	if err != nil {
		t.Fatalf("NewTaskGrantSigner: %v", err)
	}
	return signer
}

func TestTaskGrantSignerIssuesCachesAndRefreshes(t *testing.T) {
	now := taskGrantTestNow()
	signer := taskGrantSignerFixture(t, &now, TaskGrantSignerOptions{Policy: TaskGrantPolicy{RefreshBefore: 20 * time.Second}})

	first, err := signer.WorkerGrantToken(context.Background())
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	again, err := signer.WorkerGrantToken(context.Background())
	if err != nil || again != first {
		t.Fatalf("cached token = %q, %v; want reuse", again, err)
	}

	// 15s left is inside the refresh window, so the next claim gets a new token.
	now = now.Add(45 * time.Second)
	refreshed, err := signer.WorkerGrantToken(context.Background())
	if err != nil {
		t.Fatalf("refresh token: %v", err)
	}
	if refreshed == first {
		t.Fatal("token inside the refresh window must be reissued")
	}
	grant, err := signer.VerifyTaskWorkerGrant(refreshed, now)
	if err != nil {
		t.Fatalf("verify refreshed: %v", err)
	}
	if grant.WorkerID != "worker-1" || len(grant.Consumers) != 2 {
		t.Fatalf("grant = %#v", grant)
	}
	if grant.Expires != now.Add(time.Minute).Unix() {
		t.Fatalf("expires = %d, want %d", grant.Expires, now.Add(time.Minute).Unix())
	}
}

func TestTaskGrantSignerRotationAcceptsOnlyKnownKeys(t *testing.T) {
	now := taskGrantTestNow()
	previousKey := []byte(strings.Repeat("p", 48))
	previous := NewTaskGrants(previousKey)
	previous.now = func() time.Time { return now }
	oldToken, err := previous.Issue("worker-1", []string{"canvas"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rotated := taskGrantSignerFixture(t, &now, TaskGrantSignerOptions{
		SigningKey: []byte(strings.Repeat("n", 48)), AcceptedKeys: [][]byte{previousKey},
	})
	if _, err := rotated.VerifyTaskWorkerGrant(oldToken, now); err != nil {
		t.Fatalf("rotation overlap must accept the previous key: %v", err)
	}
	unknown := NewTaskGrants([]byte(strings.Repeat("x", 48)))
	unknown.now = func() time.Time { return now }
	foreign, err := unknown.Issue("worker-1", []string{"canvas"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rotated.VerifyTaskWorkerGrant(foreign, now); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("unknown key error = %v, want ErrTaskGrantInvalid", err)
	}
	newToken, err := rotated.WorkerGrantToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := previous.Verify(newToken, now); err == nil {
		t.Fatal("a rotating token must be signed with the current key, not the retired one")
	}
}

func TestTaskGrantSignerFailsClosedOnConfig(t *testing.T) {
	now := taskGrantTestNow()
	key := []byte(strings.Repeat("k", 48))
	cases := []struct {
		name    string
		options TaskGrantSignerOptions
	}{
		{name: "short key", options: TaskGrantSignerOptions{SigningKey: []byte("short"), Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute}}},
		{name: "nil key", options: TaskGrantSignerOptions{Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute}}},
		{name: "empty worker", options: TaskGrantSignerOptions{SigningKey: key, Policy: TaskGrantPolicy{Consumers: []string{"canvas"}, TTL: time.Minute}}},
		{name: "empty consumers", options: TaskGrantSignerOptions{SigningKey: key, Policy: TaskGrantPolicy{WorkerID: "w", TTL: time.Minute}}},
		{name: "blank consumer", options: TaskGrantSignerOptions{SigningKey: key, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas", " "}, TTL: time.Minute}}},
		{name: "zero ttl", options: TaskGrantSignerOptions{SigningKey: key, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}}}},
		{name: "refresh window equals ttl", options: TaskGrantSignerOptions{SigningKey: key, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute, RefreshBefore: time.Minute}}},
		{name: "short accepted key", options: TaskGrantSignerOptions{SigningKey: key, AcceptedKeys: [][]byte{[]byte("short")}, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute}}},
		{name: "accepted key repeats signing key", options: TaskGrantSignerOptions{SigningKey: key, AcceptedKeys: [][]byte{key}, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute}}},
		{name: "accepted key repeats itself", options: TaskGrantSignerOptions{SigningKey: key, AcceptedKeys: [][]byte{[]byte(strings.Repeat("p", 48)), []byte(strings.Repeat("p", 48))}, Policy: TaskGrantPolicy{WorkerID: "w", Consumers: []string{"canvas"}, TTL: time.Minute}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.options.Now = func() time.Time { return now }
			if _, err := NewTaskGrantSigner(testCase.options); !errors.Is(err, ErrTaskGrantConfig) {
				t.Fatalf("error = %v, want ErrTaskGrantConfig", err)
			}
		})
	}
}

func TestTaskGrantSignerRejectsExpiredTamperedAndMissingContext(t *testing.T) {
	now := taskGrantTestNow()
	signer := taskGrantSignerFixture(t, &now, TaskGrantSignerOptions{})
	token, err := signer.WorkerGrantToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signer.VerifyTaskWorkerGrant(token, now.Add(2*time.Minute)); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("expired token error = %v", err)
	}
	if _, err := signer.VerifyTaskWorkerGrant(token+"x", now); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("tampered token error = %v", err)
	}
	if _, err := signer.WorkerGrantToken(nil); !errors.Is(err, ErrTaskGrantContext) {
		t.Fatalf("nil context error = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := signer.WorkerGrantToken(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v", err)
	}
	var nilSigner *TaskGrantSigner
	if _, err := nilSigner.WorkerGrantToken(context.Background()); !errors.Is(err, ErrTaskGrantConfig) {
		t.Fatalf("nil signer error = %v", err)
	}
	if _, err := nilSigner.VerifyTaskWorkerGrant(token, now); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("nil signer verify error = %v", err)
	}
}
