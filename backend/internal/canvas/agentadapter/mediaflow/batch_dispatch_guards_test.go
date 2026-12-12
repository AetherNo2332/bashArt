package mediaflow

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestBatchDispatchRejectsUnrelatedListChanges(t *testing.T) {
	for _, change := range []string{"remove", "reorder", "body", "arguments_whitespace", "type", "signature", "cursor", "task"} {
		t.Run(change, func(t *testing.T) {
			runtime, store, runner, call, facts := dispatchFixture(t)
			first := Call{ID: "first"}
			first.Function.Name, first.Function.Arguments = "read_canvas", "{}"
			second := first
			second.ID = "second"
			var baseline map[string]json.RawMessage
			json.Unmarshal(store.run.Checkpoint, &baseline)
			baseline["calls"], _ = json.Marshal([]Call{first, second})
			store.run.Checkpoint, _ = json.Marshal(baseline)
			proposal := []Call{first, second, call}
			facts.CallIndex = 2
			switch change {
			case "remove":
				proposal, facts.CallIndex = []Call{second, call}, 1
			case "reorder":
				proposal[0], proposal[1] = second, first
			case "body":
				proposal[0].Function.Name = "delete_canvas"
			case "arguments_whitespace":
				proposal[0].Function.Arguments = "{ }"
			case "type":
				proposal[0].Type = "changed"
			case "signature":
				proposal[0].ThoughtSignature = "changed"
			case "cursor", "task":
				proposal = []Call{call, second}
				baseline["calls"], _ = json.Marshal(proposal)
				store.run.Checkpoint, _ = json.Marshal(baseline)
				facts.CallIndex = 0
				if change == "cursor" {
					facts.PiToolBatchTaskID = "old"
					baseline["callIndex"] = json.RawMessage("1")
					store.run.Checkpoint, _ = json.Marshal(baseline)
				}
			}
			facts.Calls, _ = json.Marshal(proposal)
			before := string(store.run.Checkpoint)
			if err := runtime.ControlBatchWithDispatch(store.run, call, facts); !errors.Is(err, ErrConflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
				t.Fatal("unrelated dispatch alteration leaked effects")
			}
		})
	}
}

func TestBatchDispatchRejectsConcurrentBatchWinner(t *testing.T) {
	runtime, store, runner, call, facts := dispatchFixture(t)
	baseline := store.run
	var fields map[string]json.RawMessage
	json.Unmarshal(store.run.Checkpoint, &fields)
	fields["mediaBatch"] = json.RawMessage(`{"id":"batch","callId":"winner","phase":"done","items":[]}`)
	store.run.Checkpoint, _ = json.Marshal(fields)
	before := string(store.run.Checkpoint)
	if err := runtime.ControlBatchWithDispatch(baseline, call, facts); err == nil {
		t.Fatal("expected concurrent batch conflict")
	}
	if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
		t.Fatal("concurrent batch winner overwritten")
	}
}

func TestBatchDispatchPreservesEntirePersistedPrefix(t *testing.T) {
	runtime, store, _, call, facts := dispatchFixture(t)
	old := json.RawMessage(`{"id":"old","function":{"name":"read_canvas","arguments":"{}","extension":{"large":9007199254740993}},"extension":{"winner":true}}`)
	var baseline map[string]json.RawMessage
	json.Unmarshal(store.run.Checkpoint, &baseline)
	baseline["calls"], _ = json.Marshal([]json.RawMessage{old})
	store.run.Checkpoint, _ = json.Marshal(baseline)
	var typed Call
	json.Unmarshal(old, &typed)
	proposal, _ := json.Marshal([]Call{typed, call})
	var entries []map[string]json.RawMessage
	json.Unmarshal(proposal, &entries)
	entries[0]["extension"] = json.RawMessage(`{"winner":false}`)
	facts.Calls, _ = json.Marshal(entries)
	facts.CallIndex = 1
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(store.run.Checkpoint, &baseline)
	var persisted []json.RawMessage
	json.Unmarshal(baseline["calls"], &persisted)
	if string(persisted[0]) != string(old) {
		t.Fatalf("persisted prefix lost raw winner: %s", persisted[0])
	}
}

func TestBatchDispatchCompletedReplayDoesNotRestartOrCommit(t *testing.T) {
	for _, phase := range []string{"done", "canary_done"} {
		t.Run(phase, func(t *testing.T) {
			runtime, store, runner, call, facts := dispatchFixture(t)
			if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			json.Unmarshal(store.run.Checkpoint, &fields)
			var batchFields map[string]json.RawMessage
			json.Unmarshal(fields["mediaBatch"], &batchFields)
			batchFields["phase"], _ = json.Marshal(phase)
			fields["mediaBatch"], _ = json.Marshal(batchFields)
			store.run.Checkpoint, _ = json.Marshal(fields)
			before := string(store.run.Checkpoint)
			if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
				t.Fatal(err)
			}
			if string(store.run.Checkpoint) != before || len(store.commits) != 1 || runner.starts != 1 {
				t.Fatal("completed replay reopened batch or duplicated effects")
			}
		})
	}
}

func TestBatchDispatchCompletedRetryReplayDoesNotResubmit(t *testing.T) {
	runtime, store, runner, call, facts := dispatchFixture(t)
	call.Function.Arguments = `{"action":"retry","items":[{"index":0}]}`
	facts.Calls, _ = json.Marshal([]Call{call})
	var fields map[string]json.RawMessage
	json.Unmarshal(store.run.Checkpoint, &fields)
	fields["calls"] = facts.Calls
	fields["piToolBatchTaskId"], _ = json.Marshal(facts.PiToolBatchTaskID)
	fields["mediaBatch"] = json.RawMessage(`{"id":"batch","callId":"control","phase":"done","items":[{"status":"succeeded","attempts":1}],"maxRetries":2}`)
	store.run.Checkpoint, _ = json.Marshal(fields)
	before := string(store.run.Checkpoint)
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
		t.Fatal("completed retry replay resubmitted or reopened batch")
	}
}

type dispatchIdentityStore struct {
	*dispatchStore
	current Identity
}

func (s *dispatchIdentityStore) MutateRun(_ Identity, mutate func(Transaction) error) error {
	return mutate(s)
}
func (s *dispatchIdentityStore) Current() Run {
	run := s.run
	run.Identity = s.current
	return run
}

func TestBatchDispatchRechecksTransactionIdentity(t *testing.T) {
	for _, field := range []string{"user", "run", "revision", "empty_user", "empty_run"} {
		t.Run(field, func(t *testing.T) {
			runtime, store, runner, call, facts := dispatchFixture(t)
			id := store.run.Identity
			switch field {
			case "user":
				id.UserID = "other"
			case "run":
				id.RunID = "other"
			case "revision":
				id.Revision++
			case "empty_user":
				store.run.UserID, id.UserID = "", ""
			case "empty_run":
				store.run.RunID, id.RunID = "", ""
			}
			runtime.deps.Runs = &dispatchIdentityStore{dispatchStore: store, current: id}
			before := string(store.run.Checkpoint)
			if err := runtime.ControlBatchWithDispatch(store.run, call, facts); !errors.Is(err, ErrConflict) {
				t.Fatalf("expected current identity conflict, got %v", err)
			}
			if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
				t.Fatal("transaction identity mismatch leaked effects")
			}
		})
	}
}
