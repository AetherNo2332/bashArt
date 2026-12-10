package application

import (
	"encoding/json"
	"testing"
)

func TestCanvasRawPreservesLargeNumbers(t *testing.T) {
	const big = "9007199254740993"
	cases := []struct {
		name   string
		call   func(json.RawMessage) (json.RawMessage, error)
		input  string
		output string
	}{
		{"objects", DomainObjectsRaw, `[{"id":"node","metadata":{"charge":` + big + `}}]`, `{"node":{"id":"node","metadata":{"charge":` + big + `}}}`},
		{"document", DocumentRaw, `{"charge":` + big + `}`, `{"charge":` + big + `}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.call(json.RawMessage(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.output {
				t.Fatalf("number changed: %s", got)
			}
		})
	}
	node, err := AddedNodeRaw(json.RawMessage(`{"id":"node","nodeType":"image","metadata":{"charge":` + big + `},"position":{"x":` + big + `,"y":0}}`))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Metadata struct {
			Charge json.Number `json:"charge"`
		} `json:"metadata"`
		Position struct {
			X json.Number `json:"x"`
		} `json:"position"`
	}
	if err := json.Unmarshal(node, &got); err != nil {
		t.Fatal(err)
	}
	if got.Metadata.Charge.String() != big || got.Position.X.String() != big {
		t.Fatalf("node numbers changed: %s", node)
	}
}
func TestCanvasRawRejectsTrailingValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		call  func(json.RawMessage) (json.RawMessage, error)
		input string
	}{
		{"objects", DomainObjectsRaw, `[] {}`},
		{"document", DocumentRaw, `{} []`},
		{"node", AddedNodeRaw, `{} true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.call(json.RawMessage(tc.input)); err == nil {
				t.Fatal("trailing JSON accepted")
			}
		})
	}
}
