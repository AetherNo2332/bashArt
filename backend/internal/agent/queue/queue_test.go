package queue

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestQueueDeterministicMessageIDConcurrent(t *testing.T) {
	const workers = 64
	ids := make([]string, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for index := 0; index < workers; index++ {
		go func(index int) {
			defer wg.Done()
			ids[index] = MessageID("am", "user", "idem-key")
		}(index)
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("concurrent ids diverged: %q != %q", id, ids[0])
		}
	}
	if ids[0] == MessageID("am", "other-user", "idem-key") {
		t.Fatal("different owners share a message ID")
	}
	if ids[0] == MessageID("am", "user", "other-key") {
		t.Fatal("different keys share a message ID")
	}
}

func TestQueueReplayFailsClosed(t *testing.T) {
	if err := MatchReplay("fp", "conversation", "fp", "conversation"); err != nil {
		t.Fatalf("matching replay rejected: %v", err)
	}
	for name, test := range map[string][4]string{
		"fingerprint drift":  {"fp", "conversation", "other", "conversation"},
		"conversation drift": {"fp", "conversation", "fp", "other"},
		"empty prior":        {"", "conversation", "fp", "conversation"},
		"empty incoming":     {"fp", "conversation", "", "conversation"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := MatchReplay(test[0], test[1], test[2], test[3]); !errors.Is(err, ErrReplayConflict) {
				t.Fatalf("replay error = %v", err)
			}
		})
	}
}

func TestQueueTaskAdmissionFailsClosed(t *testing.T) {
	if !TaskAdmissionIsCurrent("task", "run", "run") {
		t.Fatal("matching admission rejected")
	}
	for _, test := range [][3]string{
		{"", "run", "run"}, {"task", "", "run"}, {"task", "run", ""},
		{"task", "run-a", "run-b"},
	} {
		if TaskAdmissionIsCurrent(test[0], test[1], test[2]) {
			t.Fatalf("admission accepted: %+v", test)
		}
	}
}

func TestQueueRetryAndDeliveryRules(t *testing.T) {
	if RetryDelay(0) != time.Second || RetryDelay(3) != 8*time.Second || RetryDelay(100) != 64*time.Second || RetryDelay(-4) != time.Second {
		t.Fatalf("retry delays = %s %s %s %s", RetryDelay(0), RetryDelay(3), RetryDelay(100), RetryDelay(-4))
	}
	if ReceiptDelivery("dispatching") != "queued" || ReceiptDelivery("interjected") != "interjected" {
		t.Fatal("receipt delivery projection changed")
	}
	if NormalizeDispatchLimit(0) != DefaultDispatchLimit || NormalizeDispatchLimit(101) != DefaultDispatchLimit || NormalizeDispatchLimit(10) != 10 {
		t.Fatal("dispatch limit normalization changed")
	}
}

func TestQueueFingerprintStable(t *testing.T) {
	first, err := Fingerprint(map[string]string{"b": "2", "a": "1"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Fingerprint(map[string]string{"a": "1", "b": "2"})
	if err != nil {
		t.Fatal(err)
	}
	if first != second || len(first) != 64 {
		t.Fatalf("fingerprints = %q %q", first, second)
	}
	if _, err := Fingerprint(make(chan int)); err == nil {
		t.Fatal("unencodable fingerprint accepted")
	}
	raw, err := json.Marshal(map[string]string{"a": "1", "b": "2"})
	if err != nil {
		t.Fatal(err)
	}
	if Digest(raw) != first {
		t.Fatal("Digest and Fingerprint disagree for the same JSON")
	}
}
