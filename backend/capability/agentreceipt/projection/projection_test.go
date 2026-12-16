package projection

import (
	"errors"
	"testing"
)

func TestProjectMapsJournalStatesToView(t *testing.T) {
	p, err := New(Deps{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	base := Receipt{OperationKey: "opk_1", CallID: "call_1", ToolName: "canvas.node.set"}
	cases := []struct {
		status string
		state  string
		hasRes bool
	}{
		{"intent", "pending", false},
		{"succeeded", "applied", true},
		{"failed", "failed", false},
		{"something-new", "unknown", false},
	}
	for _, tc := range cases {
		in := base
		in.Status = tc.status
		v, err := p.Project(in)
		if err != nil {
			t.Fatalf("Project(%s): %v", tc.status, err)
		}
		if v.OperationKey != "opk_1" || v.CallID != "call_1" || v.ToolName != "canvas.node.set" || v.State != tc.state || v.HasResult != tc.hasRes {
			t.Fatalf("status %s projected to %+v", tc.status, v)
		}
	}
}

func TestProjectRejectsIncompleteReceipt(t *testing.T) {
	p, _ := New(Deps{})
	for _, r := range []Receipt{
		{CallID: "c", ToolName: "t", Status: "intent"},
		{OperationKey: "o", ToolName: "t", Status: "intent"},
		{OperationKey: "o", CallID: "c", Status: "intent"},
	} {
		if _, err := p.Project(r); !errors.Is(err, ErrInvalid) {
			t.Fatalf("incomplete receipt must be invalid: %+v -> %v", r, err)
		}
	}
	var nilT *T
	if _, err := nilT.Project(Receipt{OperationKey: "o", CallID: "c", ToolName: "t"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil projection must be invalid: %v", err)
	}
}
