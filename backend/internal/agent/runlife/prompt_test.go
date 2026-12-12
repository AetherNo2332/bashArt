package runlife

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/generation"
)

func TestPromptWireOrderingAndMemoryDeduplication(t *testing.T) {
	input := PromptInput{System: "base", Business: promptcontract.BusinessPolicy{Suffix: "business"}, History: []generation.TextMessage{{Role: "user", Content: "old"}, {Role: "assistant", Content: "answer"}}, Prompt: "current", EpisodeID: "episode", CanvasSummary: "catalog", MemoryText: "memory", Tools: json.RawMessage(`[{"function":{"name":"task_get"}}]`)}
	result, err := BuildPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		System   string                   `json:"systemPrompt"`
		Messages []generation.TextMessage `json:"messages"`
	}
	if err := json.Unmarshal(result.Canonical, &wire); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "", "drama_episode", "canvas_catalog", "agent_memory_doc", ""}
	var sources []string
	for _, message := range wire.Messages {
		sources = append(sources, message.AgentContextSource)
	}
	if !reflect.DeepEqual(sources, want) || wire.System != "basebusiness" || wire.Messages[len(wire.Messages)-1].Content != "current" {
		t.Fatalf("wire: %+v", wire)
	}
	input.History = append(input.History, generation.TextMessage{Role: "user", Content: "existing-memory", AgentContextSource: "agent_memory_doc"})
	result, err = BuildPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(result.Canonical, &wire); err != nil {
		t.Fatal(err)
	}
	memories := 0
	for _, message := range wire.Messages {
		if message.AgentContextSource == "agent_memory_doc" {
			memories++
		}
	}
	if memories != 1 {
		t.Fatalf("memory duplicated: %d", memories)
	}
}

func TestResolvedFingerprintMatchesLegacyWireHash(t *testing.T) {
	request := json.RawMessage(`{"prompt":"one"}`)
	skills := json.RawMessage(`[{"id":"s"}]`)
	capabilities := json.RawMessage(`{"tools":{"read":1}}`)
	got, err := ResolvedFingerprint(request, skills, capabilities)
	if err != nil {
		t.Fatal(err)
	}
	old, err := json.Marshal(map[string]any{"request": request, "skills": skills, "capabilities": capabilities})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(old)
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("fingerprint drift: %s", got)
	}
}
