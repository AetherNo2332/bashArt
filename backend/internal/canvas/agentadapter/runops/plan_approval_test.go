package runops

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
)

func TestPlanApprovalPatchRejectsConcurrentApprovalAndPreservesUnknownFields(t *testing.T) {
	before := json.RawMessage(`{"approval":null,"opaque":{"counter":9007199254740993}}`)
	call := routeTestCall("plan_update", `{"items":[]}`)
	transition, err := RequestPlanApproval(before, "run", 2, 3, call, agentadapter.MutationPreview{Kind: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := checkpointpatch.Apply(before, transition.Changes)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(updated, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["opaque"]) != `{"counter":9007199254740993}` {
		t.Fatalf("unknown field changed: %s", fields["opaque"])
	}
	var approval struct {
		ID string `json:"approvalId"`
	}
	if err := json.Unmarshal(fields["approval"], &approval); err != nil || approval.ID != "run-2-3" {
		t.Fatalf("approval identity=%q err=%v", approval.ID, err)
	}
	_, err = checkpointpatch.Apply(json.RawMessage(`{"approval":{"approvalId":"other"}}`), transition.Changes)
	if !errors.Is(err, checkpointpatch.ErrConflict) {
		t.Fatalf("concurrent approval overwrite was not rejected: %v", err)
	}
}

func TestPlanApprovalRejectsInvalidCheckpointAndArguments(t *testing.T) {
	for _, raw := range []string{"null", "[]", "{"} {
		_, err := RequestPlanApproval(json.RawMessage(raw), "run", 1, 0, routeTestCall("plan_update", `{}`), agentadapter.MutationPreview{})
		if err == nil {
			t.Fatalf("accepted invalid checkpoint %s", raw)
		}
	}
	_, err := RequestPlanApproval(json.RawMessage(`{}`), "run", 1, 0, routeTestCall("plan_update", `{`), agentadapter.MutationPreview{})
	if err == nil {
		t.Fatal("invalid event arguments must not publish a transition")
	}
}
