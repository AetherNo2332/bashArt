package main

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestAgentExecutionJSONPreservesWireAndErrors(t *testing.T) {
	want := json.RawMessage(`{"payload":{"integer":9007199254740993,"nested":[null,{"unknown":true}]}}`)
	raw, err := agentExecutionJSON(want, nil)
	if err != nil || string(raw) != string(want) {
		t.Fatalf("wire changed: %s, %v", raw, err)
	}
	sentinel := errors.New("service rejected")
	if raw, err := agentExecutionJSON(make(chan int), sentinel); raw != nil || !errors.Is(err, sentinel) {
		t.Fatalf("service error lost: %s, %v", raw, err)
	}
	for _, value := range []any{make(chan int), json.RawMessage(`{"broken":`)} {
		if raw, err := agentExecutionJSON(value, nil); raw != nil || err == nil {
			t.Fatalf("marshal failure hidden: %s, %v", raw, err)
		}
	}
	var absent *struct{ ID string }
	if raw, err := agentExecutionJSON(absent, nil); err != nil || string(raw) != "null" {
		t.Fatalf("typed nil response changed: %s, %v", raw, err)
	}
}

func TestAgentExecutionAdapterRejectsMalformedModelRequestBeforeService(t *testing.T) {
	adapter := agentExecutionAdapter{}
	for _, body := range []string{`{`, `{"unknown":true}`, `{} {}`} {
		for _, preflight := range []bool{false, true} {
			var raw json.RawMessage
			var err error
			if preflight {
				raw, err = adapter.PiModelPreflight("user", "run", "owner", json.RawMessage(body))
			} else {
				raw, err = adapter.PiModelStep("user", "run", "owner", json.RawMessage(body))
			}
			if err == nil || raw != nil {
				t.Fatalf("invalid model request accepted: %q %s %v", body, raw, err)
			}
		}
	}
}
