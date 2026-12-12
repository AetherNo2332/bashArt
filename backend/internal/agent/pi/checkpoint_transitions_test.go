package pi

import (
	"encoding/json"
	"errors"
	"testing"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentskill "yingce/backend/internal/agent/skill"
)

func TestSkillCheckpointChargesOnceAndFailsClosed(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"readToolCalls":1,"unknown":9007199254740993}`)}
	next, changed, err := ChargeSkillCheckpoint(start, "page", 2)
	if err != nil || !changed {
		t.Fatalf("charge: changed=%v err=%v", changed, err)
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(next.Raw, &fields)
	if string(fields["unknown"]) != "9007199254740993" {
		t.Fatal("opaque integer was changed")
	}
	_, changed, err = ChargeSkillCheckpoint(next, "page", 2)
	if err != nil || changed {
		t.Fatalf("replay: changed=%v err=%v", changed, err)
	}
	failed, _, err := ChargeSkillCheckpoint(next, "other", 2)
	var exhausted *SkillReadBudgetExhausted
	if !errors.As(err, &exhausted) || exhausted.Count != 3 || failed.Raw != nil {
		t.Fatalf("exhaustion: %+v %v", failed, err)
	}
}

func TestOverflowCheckpointRequiresExactFailedTask(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"activeTaskId":"a","piModelFailureTaskId":"a","piModelStepFingerprint":"f"}`)}
	read := func(string) (NativeTask, string, error) {
		return NativeTask{ID: "other", Status: "failed"}, "context_length_exceeded", nil
	}
	if _, err := RecoverOverflowCheckpoint(start, read); err == nil {
		t.Fatal("accepted a different task")
	}
	read = func(string) (NativeTask, string, error) {
		return NativeTask{ID: "a", Status: "failed"}, "context_length_exceeded", nil
	}
	next, err := RecoverOverflowCheckpoint(start, read)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(next.Raw, &fields)
	if string(fields["activeTaskId"]) != `""` || string(fields["piModelStepFingerprint"]) != `""` {
		t.Fatal("overflow acknowledgement did not clear the step")
	}
}

func TestFailureRecoveryPreservesActiveOverflowUntilAcknowledged(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"activeTaskId":"a","calls":[{}],"callIndex":2,"private":9007199254740993}`)}
	next, err := ApplyFailureRecovery(start, "a", FailureRetry{}, TurnDecision{Status: "continue", Reason: "context_overflow"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(next.Raw, &fields)
	if string(fields["activeTaskId"]) != `"a"` || string(fields["calls"]) != "null" || string(fields["callIndex"]) != "0" || string(fields["private"]) != "9007199254740993" {
		t.Fatalf("recovery = %s", next.Raw)
	}
}

func TestSnapshotFrozenSkillRecoveryStopsAtFailedPersistence(t *testing.T) {
	cause := errors.New("frozen file gone")
	cas := errors.New("CAS rejected")
	cleanup := false
	_, err := SnapshotNativeSkills(true, SnapshotSkillRecoveryPorts{
		Read:      func() ([]agentskill.NativeSnapshot, error) { return nil, cause },
		Permanent: func(error) bool { return true }, Fail: func(string) error { return cas },
		Cleanup: func() error { cleanup = true; return nil },
	})
	if !errors.Is(err, cas) || cleanup {
		t.Fatalf("err=%v cleanup=%v", err, cleanup)
	}
}

func TestCheckpointInterjectionDeliveryKeepsOpaqueEntries(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"pendingInterjections":[{"id":"one","private":9007199254740993},{"id":"two","private":9007199254740995}],"canonical":{"toolChoice":"required","private":9007199254740997},"completionNudges":4}`)}
	pending := []InterjectionDelivery{{ID: "one", Content: "hello"}}
	if _, _, err := DeliverCheckpointInterjections(start, []string{"one"}, json.RawMessage(`"other"`), pending); err == nil {
		t.Fatal("accepted interjection absent from message")
	}
	next, delivered, err := DeliverCheckpointInterjections(start, []string{"one"}, json.RawMessage(`"hello"`), pending)
	if err != nil || len(delivered) != 1 {
		t.Fatalf("delivery=%v err=%v", delivered, err)
	}
	var view struct {
		Pending []struct {
			ID      string
			Private json.RawMessage
		} `json:"pendingInterjections"`
		Canonical struct {
			ToolChoice string
			Private    json.RawMessage
		} `json:"canonical"`
		Nudges int `json:"completionNudges"`
	}
	if err := json.Unmarshal(next.Raw, &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Pending) != 1 || view.Pending[0].ID != "two" || string(view.Pending[0].Private) != "9007199254740995" || string(view.Canonical.Private) != "9007199254740997" || view.Canonical.ToolChoice != "auto" || view.Nudges != 0 {
		t.Fatalf("delivery checkpoint=%s", next.Raw)
	}
	if _, _, err := DeliverCheckpointInterjections(start, []string{"missing"}, json.RawMessage(`"hello"`), []InterjectionDelivery{{ID: "missing", Content: "hello"}}); err == nil {
		t.Fatal("accepted a pending projection absent from the checkpoint")
	}
}

func TestNativeCallPlanRejectsBusyBeforeMutation(t *testing.T) {
	native := &NativeCompaction{ActiveCall: "old", Calls: map[string]NativeCall{"old": {TaskID: "task"}}}
	_, err := PlanNativeCall(native, NativeModelRequest{CallID: "new"}, "f", NativeModelSelection{}, func(string) (NativeTask, error) {
		return NativeTask{Status: "running"}, nil
	})
	if err == nil || native.ActiveCall != "old" || len(native.Calls) != 1 {
		t.Fatalf("native=%+v err=%v", native, err)
	}
}
