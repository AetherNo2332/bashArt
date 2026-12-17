package main

import (
	"encoding/json"
	"os"
	"testing"
)

// TestCommittedToolSchemaIsCurrent is the byte-for-byte stale check: the
// committed agent/harness/TOOL_SCHEMA.json must equal what this command renders
// from the same explicit provider list the server assemblies. No database or
// network is opened to produce it.
func TestCommittedToolSchemaIsCurrent(t *testing.T) {
	body, count, err := render()
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if count < 0 {
		t.Fatalf("negative tool count: %d", count)
	}
	if !json.Valid(body) {
		t.Fatalf("rendered schema is not valid json: %s", body)
	}
	const golden = "../../../agent/harness/TOOL_SCHEMA.json"
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read committed schema %s: %v", golden, err)
	}
	if string(body) != string(want) {
		t.Fatalf("agent/harness/TOOL_SCHEMA.json is stale; regenerate with: go run ./cmd/export-agent-tool-schema -out %s", golden)
	}
	if len(body) == 0 || body[len(body)-1] != '\n' {
		t.Fatal("rendered schema must end with a trailing newline")
	}
}

func TestRunWritesRenderedBytes(t *testing.T) {
	out := t.TempDir() + "/TOOL_SCHEMA.json"
	if err := run(out); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	want, _, err := render()
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if string(got) != string(want) {
		t.Fatal("run wrote bytes that differ from render")
	}
}
