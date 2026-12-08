package previs

import "testing"

func TestTargetForCanvas(t *testing.T) {
	target := TargetForCanvas(" canvas-a ")
	if target.Kind != KindCanvas || target.ID != "canvas-a" || !target.Valid() {
		t.Fatalf("unexpected target: %#v", target)
	}
	if TargetForCanvas(" ").Valid() {
		t.Fatal("blank canvas target is valid")
	}
	if Consumer != "previs" {
		t.Fatalf("consumer = %q", Consumer)
	}
}
