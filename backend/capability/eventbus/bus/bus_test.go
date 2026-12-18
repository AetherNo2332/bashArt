package bus

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/eventbus/api"
)

func recv(t *testing.T, ch <-chan api.Message) api.Message {
	t.Helper()
	select {
	case m, ok := <-ch:
		if !ok {
			t.Fatal("channel closed unexpectedly")
		}
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for message")
		return api.Message{}
	}
}

func TestPublishDeliversToMatchingTopicOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	subA, err := b.Subscribe(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	subB, err := b.Subscribe(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Publish(ctx, api.Message{Topic: "a", Payload: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	m := recv(t, subA)
	if m.Topic != "a" || string(m.Payload) != "x" {
		t.Fatalf("got %+v", m)
	}
	select {
	case m := <-subB:
		t.Fatalf("topic b received %+v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestCoalescesWhileUnread(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b, _ := New(Deps{})
	ch, err := b.Subscribe(ctx, "t")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := b.Publish(ctx, api.Message{Topic: "t", Payload: []byte{byte(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	// Publish never blocks even though nobody read; one pending wake survives.
	recv(t, ch)
	select {
	case m := <-ch:
		t.Fatalf("expected coalesced single wake, got %+v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestCancelClosesChannelAndCleansUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	b, _ := New(Deps{})
	ch, err := b.Subscribe(ctx, "t")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected closed channel after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("channel not closed after cancel")
	}
	// Cancelled context cannot subscribe or publish.
	if _, err := b.Subscribe(ctx, "t"); !errors.Is(err, context.Canceled) {
		t.Fatalf("subscribe on cancelled ctx err = %v", err)
	}
	if err := b.Publish(ctx, api.Message{Topic: "t"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("publish on cancelled ctx err = %v", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.topics) != 0 {
		t.Fatalf("topics leak: %v", b.topics)
	}
}

func TestRejectsEmptyTopic(t *testing.T) {
	ctx := context.Background()
	b, _ := New(Deps{})
	if err := b.Publish(ctx, api.Message{Topic: "  "}); !errors.Is(err, api.ErrInvalidTopic) {
		t.Fatalf("publish err = %v", err)
	}
	if _, err := b.Subscribe(ctx, ""); !errors.Is(err, api.ErrInvalidTopic) {
		t.Fatalf("subscribe err = %v", err)
	}
}
