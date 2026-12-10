package text

import (
	"errors"
	"strings"
	"testing"
)

func TestPublisherBatchesThresholdAndFinalClose(t *testing.T) {
	var writes []string
	p := NewPublisher(PublisherOptions{Append: func(value string) error { writes = append(writes, value); return nil }})
	p.Publish("first")
	if len(writes) != 0 {
		t.Fatal("small delta flushed early")
	}
	p.Publish(strings.Repeat("x", PublisherFlushBytes))
	if len(writes) != 1 || writes[0] != "first"+strings.Repeat("x", PublisherFlushBytes) {
		t.Fatalf("threshold writes: %#v", writes)
	}
	p.Publish("tail")
	p.Close()
	p.Close()
	p.Publish("after-close")
	if len(writes) != 2 || writes[1] != "tail" {
		t.Fatalf("close writes: %#v", writes)
	}
}
func TestPublisherDisablesAndWarnsOnceAfterFailure(t *testing.T) {
	calls, warnings := 0, 0
	failure := errors.New("append failed")
	p := NewPublisher(PublisherOptions{Append: func(string) error { calls++; return failure }, Warn: func(err error) {
		warnings++
		if err != failure {
			t.Errorf("lost append error: %v", err)
		}
	}})
	p.Publish("pending")
	p.flush()
	p.Publish("ignored")
	p.Close()
	p.flush()
	if calls != 1 || warnings != 1 {
		t.Fatalf("calls=%d warnings=%d", calls, warnings)
	}
}
