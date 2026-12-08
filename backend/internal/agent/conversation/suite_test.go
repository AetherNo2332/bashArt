package conversation

import (
	"errors"
	"strings"
	"testing"
)

func TestConversationValidateName(t *testing.T) {
	for _, name := range []string{"第一场分镜", "episode-1", "a_b c", "123"} {
		if err := ValidateName(name); err != nil {
			t.Fatalf("ValidateName(%q) failed: %v", name, err)
		}
	}
	cases := []struct {
		name string
		want error
	}{
		{"", ErrNameEmpty},
		{"   ", ErrNameBlank},
		{strings.Repeat("场", NameMaxRunes+1), nil},
		{"bad/name", nil},
		{"bad\nname", nil},
		{"bad\x00name", nil},
	}
	for _, tc := range cases {
		err := ValidateName(tc.name)
		if err == nil {
			t.Fatalf("ValidateName(%q) must fail", tc.name)
		}
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Fatalf("ValidateName(%q) = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestConversationMessageText(t *testing.T) {
	if got, err := MessageText("  hello  "); err != nil || got != "hello" {
		t.Fatalf("MessageText() = %q, %v", got, err)
	}
	if _, err := MessageText("   "); !errors.Is(err, ErrMessageEmpty) {
		t.Fatalf("blank message error = %v", err)
	}
	if _, err := MessageText("bad\x00text"); !errors.Is(err, ErrMessageInvalid) {
		t.Fatalf("null message error = %v", err)
	}
	if _, err := MessageText(strings.Repeat("长", MessageMaxRunes+1)); err == nil {
		t.Fatal("oversized message must fail")
	}
}

func TestConversationPermissionRank(t *testing.T) {
	if PermissionRank("request_approval") != 1 || PermissionRank("auto") != 2 {
		t.Fatal("known permission modes changed rank")
	}
	if PermissionRank("") != -1 || PermissionRank("AUTO") != -1 || PermissionRank("auto ") != -1 {
		t.Fatal("unknown permission modes must fail closed")
	}
}

func TestConversationIdempotencyKeysAreStable(t *testing.T) {
	if got := CreateIdempotencyKey("run-1", "第一场"); got != "conv-create:run-1:第一场" {
		t.Fatalf("CreateIdempotencyKey() = %q", got)
	}
	if got := MessageID("run-1", "call-1"); got != "conv-send:run-1:call-1" {
		t.Fatalf("MessageID() = %q", got)
	}
}

func TestConversationChildStatus(t *testing.T) {
	if ChildState("") != "unknown" || ChildState("waiting_approval") != "waiting_approval" ||
		ChildState("completed") != "done" || ChildState("running") != "running" {
		t.Fatal("child state mapping changed")
	}
	signature, pending := ChildStatusSignature([]ChildStatus{
		{Name: "a", Status: "running"},
		{Name: "b", Status: "completed"},
		{Name: "c", Status: "failed"},
	})
	if signature != "running|completed|failed" || pending != 1 {
		t.Fatalf("signature = %q, pending = %d", signature, pending)
	}
}

func TestConversationQueueIsFIFOAndIdempotent(t *testing.T) {
	queue := NewQueue()
	first := QueuedMessage{ID: "m1", SenderRunID: "run-1", TargetConversationID: "conv-2", Text: "first"}
	second := QueuedMessage{ID: "m2", SenderRunID: "run-1", TargetConversationID: "conv-2", Text: "second"}
	if err := queue.Enqueue(first); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(second); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(first); !errors.Is(err, ErrQueueDuplicate) {
		t.Fatalf("duplicate enqueue error = %v", err)
	}
	if queue.Len() != 2 {
		t.Fatalf("Len() = %d", queue.Len())
	}
	drained := queue.Drain()
	if len(drained) != 2 || drained[0].ID != "m1" || drained[1].ID != "m2" {
		t.Fatalf("Drain() = %#v", drained)
	}
	if queue.Len() != 0 || len(queue.Drain()) != 0 {
		t.Fatal("drained queue must be empty")
	}
	if err := queue.Enqueue(first); !errors.Is(err, ErrQueueDuplicate) {
		t.Fatal("drained message ID must stay deduplicated")
	}
}

func TestConversationQueueFailsClosed(t *testing.T) {
	var nilQueue *Queue
	if err := nilQueue.Enqueue(QueuedMessage{ID: "m1"}); !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("nil queue error = %v", err)
	}
	queue := NewQueue()
	cases := []QueuedMessage{
		{ID: "", SenderRunID: "run", TargetConversationID: "conv", Text: "text"},
		{ID: "m1", SenderRunID: " ", TargetConversationID: "conv", Text: "text"},
		{ID: "m1", SenderRunID: "run", TargetConversationID: "", Text: "text"},
		{ID: "m1", SenderRunID: "run", TargetConversationID: "conv", Text: "  "},
	}
	for _, message := range cases {
		if err := queue.Enqueue(message); !errors.Is(err, ErrQueueInvalid) {
			t.Fatalf("Enqueue(%#v) error = %v", message, err)
		}
	}
	if queue.Len() != 0 {
		t.Fatal("invalid messages must not be queued")
	}
}
