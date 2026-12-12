package worker

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func taskGrantTestNow() time.Time {
	return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
}

func TestTaskGrantIssueAndVerify(t *testing.T) {
	grants := NewTaskGrants([]byte(strings.Repeat("t", 48)))
	grants.now = taskGrantTestNow
	token, err := grants.Issue("worker-1", []string{" canvas ", "ecommerce", "canvas"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, "task.") {
		t.Fatalf("token prefix = %q, want task.", token)
	}
	grant, err := grants.Verify(token, taskGrantTestNow().Add(30*time.Second))
	if err != nil {
		t.Fatalf("verify = %v", err)
	}
	if grant.WorkerID != "worker-1" {
		t.Fatalf("worker = %q", grant.WorkerID)
	}
	if len(grant.Consumers) != 2 || grant.Consumers[0] != "canvas" || grant.Consumers[1] != "ecommerce" {
		t.Fatalf("consumers = %#v, want normalized dedupe", grant.Consumers)
	}
	if grant.Expires != taskGrantTestNow().Add(time.Minute).Unix() {
		t.Fatalf("expires = %d", grant.Expires)
	}
}

func TestTaskGrantIssueRejectsInvalidInput(t *testing.T) {
	now := taskGrantTestNow()
	cases := []struct {
		name      string
		key       []byte
		workerID  string
		consumers []string
		ttl       time.Duration
	}{
		{name: "short key", key: []byte("short"), workerID: "worker-1", consumers: []string{"canvas"}, ttl: time.Minute},
		{name: "nil key", workerID: "worker-1", consumers: []string{"canvas"}, ttl: time.Minute},
		{name: "empty worker", key: []byte(strings.Repeat("k", 48)), consumers: []string{"canvas"}, ttl: time.Minute},
		{name: "blank worker", key: []byte(strings.Repeat("k", 48)), workerID: " ", consumers: []string{"canvas"}, ttl: time.Minute},
		{name: "empty consumers", key: []byte(strings.Repeat("k", 48)), workerID: "worker-1", ttl: time.Minute},
		{name: "blank consumer", key: []byte(strings.Repeat("k", 48)), workerID: "worker-1", consumers: []string{"canvas", " "}, ttl: time.Minute},
		{name: "zero ttl", key: []byte(strings.Repeat("k", 48)), workerID: "worker-1", consumers: []string{"canvas"}},
		{name: "negative ttl", key: []byte(strings.Repeat("k", 48)), workerID: "worker-1", consumers: []string{"canvas"}, ttl: -time.Minute},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			grants := NewTaskGrants(testCase.key)
			grants.now = func() time.Time { return now }
			if _, err := grants.Issue(testCase.workerID, testCase.consumers, testCase.ttl); !errors.Is(err, ErrTaskGrantInvalid) {
				t.Fatalf("Issue error = %v, want ErrTaskGrantInvalid", err)
			}
		})
	}
	var nilGrants *TaskGrants
	if _, err := nilGrants.Issue("worker-1", []string{"canvas"}, time.Minute); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("nil Issue error = %v", err)
	}
}

func TestTaskGrantVerifyRejectsInvalidTokens(t *testing.T) {
	now := taskGrantTestNow()
	grants := NewTaskGrants([]byte(strings.Repeat("k", 48)))
	grants.now = func() time.Time { return now }
	token, err := grants.Issue("worker-1", []string{"canvas"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		token string
	}{
		{name: "empty", token: ""},
		{name: "wrong prefix", token: strings.Replace(token, "task.", "run.", 1)},
		{name: "no prefix", token: strings.TrimPrefix(token, "task.")},
		{name: "missing signature", token: strings.Join(strings.Split(token, ".")[:2], ".")},
		{name: "tampered payload", token: strings.Replace(token, ".", ".x", 1)},
		{name: "tampered signature", token: token + "x"},
		{name: "bad signature encoding", token: "task.payload.%%%"},
		{name: "bad payload encoding", token: "task.%%%.c2ln"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := grants.Verify(testCase.token, now); !errors.Is(err, ErrTaskGrantInvalid) {
				t.Fatalf("Verify error = %v, want ErrTaskGrantInvalid", err)
			}
		})
	}
}

func TestTaskGrantVerifyRejectsExpiryAndShortKey(t *testing.T) {
	now := taskGrantTestNow()
	grants := NewTaskGrants([]byte(strings.Repeat("k", 48)))
	grants.now = func() time.Time { return now }
	token, err := grants.Issue("worker-1", []string{"canvas"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Verify(token, now.Add(time.Minute)); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("expired grant = %v, want ErrTaskGrantInvalid", err)
	}
	if _, err := grants.Verify(token, time.Time{}); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("zero now = %v, want ErrTaskGrantInvalid", err)
	}
	short := NewTaskGrants([]byte("short"))
	if _, err := short.Verify(token, now); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("short key verify = %v, want ErrTaskGrantInvalid", err)
	}
	var nilGrants *TaskGrants
	if _, err := nilGrants.Verify(token, now); !errors.Is(err, ErrTaskGrantInvalid) {
		t.Fatalf("nil verify = %v, want ErrTaskGrantInvalid", err)
	}
}
