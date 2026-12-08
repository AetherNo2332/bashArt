package prewarm

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPrewarmParseToolCanonicalizesArguments(t *testing.T) {
	cases := map[string]string{
		`{"tool":"canvas","arguments":{}}`:                     `{"tool":"canvas","arguments":"{}"}`,
		`{"tool":"canvas","arguments":null}`:                   `{"tool":"canvas","arguments":"{}"}`,
		`{"tool":"canvas","arguments":"{\"command\":\"ls\"}"}`: `{"tool":"canvas","arguments":"{\"command\":\"ls\"}"}`,
	}
	for input, want := range cases {
		item, err := ParseTool([]byte(input))
		if err != nil {
			t.Fatalf("ParseTool(%s) failed: %v", input, err)
		}
		if item.Tool != "canvas" || item.Arguments != mustArguments(t, want) {
			t.Fatalf("ParseTool(%s) = %+v", input, item)
		}
	}
	if _, err := ParseTool([]byte(`{"tool":"canvas","arguments":[]}`)); err == nil {
		t.Fatal("array arguments accepted")
	}
}

func mustArguments(t *testing.T, wire string) string {
	t.Helper()
	var raw struct {
		Arguments string `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(wire), &raw); err != nil {
		t.Fatal(err)
	}
	return raw.Arguments
}

func TestPrewarmParseProgramTransportRejectsRetiredArray(t *testing.T) {
	program, err := ParseProgramTransport([]byte(`"ls\n"`))
	if err != nil || program != "ls\n" {
		t.Fatalf("program = %q, %v", program, err)
	}
	empty, err := ParseProgramTransport([]byte(`null`))
	if err != nil || empty != "" {
		t.Fatalf("null program = %q, %v", empty, err)
	}
	if _, err := ParseProgramTransport([]byte(`[{"tool":"canvas"}]`)); err == nil {
		t.Fatal("retired array form accepted")
	}
}

func TestPrewarmMountDiffAndSubset(t *testing.T) {
	added, removed := MountDiff([]string{"a", "b"}, []string{"b", "c", "d"})
	if len(added) != 2 || added[0] != "c" || added[1] != "d" || len(removed) != 1 || removed[0] != "a" {
		t.Fatalf("added=%v removed=%v", added, removed)
	}
	if !StringSetContains([]string{"a", "b"}, nil) || !StringSetContains([]string{"a", "b"}, []string{"a"}) {
		t.Fatal("subset check rejected")
	}
	if StringSetContains([]string{"a"}, []string{"b"}) {
		t.Fatal("missing item accepted")
	}
	if !ToolCovered([]string{"canvas_get_state"}, "canvas_get_state") || ToolCovered(nil, "x") {
		t.Fatal("tool covered check failed")
	}
}

func TestPrewarmLastFailureFollowsShellSemantics(t *testing.T) {
	first := errors.New("first")
	second := errors.New("second")
	index, failed := LastFailure([]Outcome{{Err: first}, {Skipped: true}, {Err: second}})
	if !failed || index != 2 {
		t.Fatalf("last failure = %d/%v", index, failed)
	}
	if _, failed := LastFailure([]Outcome{{Err: first}, {Skipped: true}}); !failed {
		t.Fatal("trailing skip hid the last real step")
	}
	if _, failed := LastFailure([]Outcome{{Err: first}, {}}); failed {
		t.Fatal("successful last step reported failure")
	}
	if _, failed := LastFailure(nil); failed {
		t.Fatal("empty outcomes reported failure")
	}
}
