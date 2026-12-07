package agentadapter

import (
	"errors"
	"testing"
)

func TestCommandProjectionKeyIsStableAcrossReplay(t *testing.T) {
	first := CommandProjection{CanvasID: "canvas-1", RunID: "run-1", CallID: "call-1", OpID: "op-1", Revision: 3}
	replay := CommandProjection{CanvasID: "canvas-1", RunID: "run-1", CallID: "call-1", OpID: "op-1", Revision: 4}
	if first.Key() != replay.Key() {
		t.Fatalf("revision must not change projection identity: %q vs %q", first.Key(), replay.Key())
	}
	otherOp := replay
	otherOp.OpID = "op-2"
	if first.Key() == otherOp.Key() {
		t.Fatal("different ops must not share a projection key")
	}
	otherCall := replay
	otherCall.CallID = "call-2"
	if first.Key() == otherCall.Key() {
		t.Fatal("different calls must not share a projection key")
	}
}

func TestUniqueProjectionsDropsReplaysAndKeepsOrder(t *testing.T) {
	values := []CommandProjection{
		{CanvasID: "canvas-1", CallID: "call-1", OpID: "op-1"},
		{CanvasID: "canvas-1", CallID: "call-1", OpID: "op-2"},
		{CanvasID: "canvas-1", CallID: "call-1", OpID: "op-1"},
	}
	out := UniqueProjections(values)
	if len(out) != 2 || out[0].OpID != "op-1" || out[1].OpID != "op-2" {
		t.Fatalf("UniqueProjections() = %#v", out)
	}
}

func TestCommandProjectionValidateFailsClosed(t *testing.T) {
	cases := []CommandProjection{
		{CallID: "call-1", OpID: "op-1"},
		{CanvasID: "canvas-1", OpID: "op-1"},
		{CanvasID: "canvas-1", CallID: "call-1"},
	}
	for _, value := range cases {
		if err := value.Validate(); !errors.Is(err, ErrProjectionInvalid) {
			t.Fatalf("Validate(%#v) = %v, want ErrProjectionInvalid", value, err)
		}
	}
	valid := CommandProjection{CanvasID: "canvas-1", CallID: "call-1", OpID: "op-1"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid projection rejected: %v", err)
	}
}
