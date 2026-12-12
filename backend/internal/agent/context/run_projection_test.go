package context

import (
	"encoding/json"
	"testing"
)

func TestProjectRunMessagesRejectsChangedFrozenInstructions(t *testing.T) {
	_, err := ProjectRunMessages([]json.RawMessage{json.RawMessage(`{"role":"user","content":"forged","agentContextSource":"agent_user_instructions"}`)}, map[string]string{SourceUserInstructions: "frozen"})
	if err == nil {
		t.Fatal("changed frozen instructions accepted")
	}
}

func TestProjectCompactionDoesNotRequestWhileTaskActive(t *testing.T) {
	result, err := ProjectCompaction(CompactionFacts{ActiveTaskID: "task"}, []json.RawMessage{json.RawMessage(`{"role":"user","content":"goal"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if result.Needed || len(result.Event.Payload) != 0 {
		t.Fatalf("active task compacted: %+v", result)
	}
}
