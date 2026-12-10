package mediaflow

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/agent/checkpointpatch"
)

type dispatchStore struct {
	Transaction
	run        Run
	commits    []Commit
	failCommit error
}

func (s *dispatchStore) Current() Run { return s.run }
func (s *dispatchStore) MutateRun(id Identity, mutate func(Transaction) error) error {
	if id != s.run.Identity {
		return ErrConflict
	}
	before := s.run
	count := len(s.commits)
	if err := mutate(s); err != nil {
		s.run, s.commits = before, s.commits[:count]
		return err
	}
	return nil
}
func (s *dispatchStore) ReadRun(userID, runID string) (Run, error) {
	if userID != s.run.UserID || runID != s.run.RunID {
		return Run{}, ErrMissing
	}
	return s.run, nil
}
func (s *dispatchStore) PendingRuns(int) ([]Identity, error) { return nil, nil }
func (s *dispatchStore) Commit(c Commit) error {
	next, err := checkpointpatch.Apply(s.run.Checkpoint, c.Changes)
	if err != nil {
		return err
	}
	if s.failCommit != nil {
		return s.failCommit
	}
	s.run.Checkpoint = next
	s.commits = append(s.commits, c)
	return nil
}

type dispatchRunner struct{ starts int }

func (r *dispatchRunner) Start(_, _ string, _ func(context.Context) error) error {
	r.starts++
	return nil
}

func dispatchFixture(t *testing.T) (*Runtime, *dispatchStore, *dispatchRunner, Call, DispatchFacts) {
	t.Helper()
	call := Call{ID: "control"}
	call.Function.Name, call.Function.Arguments = "media_batch_control", `{"action":"continue"}`
	raw := json.RawMessage(`{"calls":[],"callIndex":0,"piToolBatchTaskId":"old","unowned":{"large":9007199254740993},"mediaBatch":{"id":"batch","callId":"original","phase":"canary_done","items":[]}}`)
	store := &dispatchStore{run: Run{Identity: Identity{UserID: "user", RunID: "run", Revision: 7}, Checkpoint: raw}}
	runner := &dispatchRunner{}
	runtime := &Runtime{deps: Dependencies{Runs: store, Runner: runner}}
	facts := DispatchFacts{Calls: json.RawMessage(`[{"id":"control","function":{"name":"media_batch_control","arguments":"{\"action\":\"continue\"}","future":9007199254740993},"future":{"enabled":true}}]`), CallIndex: 0, PiToolBatchTaskID: "new"}
	return runtime, store, runner, call, facts
}

func TestBatchDispatchAtomicCommitAndReplay(t *testing.T) {
	runtime, store, runner, call, facts := dispatchFixture(t)
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	if len(store.commits) != 1 || runner.starts != 1 {
		t.Fatalf("commits=%d starts=%d", len(store.commits), runner.starts)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(store.run.Checkpoint, &fields); err != nil {
		t.Fatal(err)
	}
	var expectedCalls, actualCalls any
	json.Unmarshal(facts.Calls, &expectedCalls)
	json.Unmarshal(fields["calls"], &actualCalls)
	if !reflect.DeepEqual(expectedCalls, actualCalls) {
		t.Fatal("raw call extensions were lost")
	}
	s, err := decodeState(store.run.Checkpoint)
	if err != nil || s.MediaBatch.CallID != call.ID || s.MediaBatch.Phase != "running" || s.PiToolBatchTaskID != "new" {
		t.Fatalf("attachment and transition differ: %s (%v)", store.run.Checkpoint, err)
	}
	if string(fields["unowned"]) != `{"large":9007199254740993}` {
		t.Fatal("unowned checkpoint changed")
	}
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	if len(store.commits) != 1 || runner.starts != 2 {
		t.Fatal("replay committed duplicate changes or failed to restart runner")
	}
}

func TestBatchDispatchRejectsInvalidProposal(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Call, *DispatchFacts)
	}{
		{"absent", func(_ *Call, f *DispatchFacts) { f.Calls = json.RawMessage(`[]`) }},
		{"cursor", func(_ *Call, f *DispatchFacts) { f.CallIndex = 1 }},
		{"negative_cursor", func(_ *Call, f *DispatchFacts) { f.CallIndex = -1 }},
		{"wrong_id", func(c *Call, _ *DispatchFacts) { c.ID = "other" }},
		{"same_id_different_body", func(c *Call, _ *DispatchFacts) { c.Function.Arguments = `{"action":"retry"}` }},
		{"wrong_tool", func(c *Call, _ *DispatchFacts) { c.Function.Name = "generate_media" }},
		{"duplicate_id", func(_ *Call, f *DispatchFacts) {
			f.Calls = json.RawMessage(`[{"id":"control","function":{"name":"media_batch_control","arguments":"{\"action\":\"continue\"}"}},{"id":"control"}]`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime, store, runner, call, facts := dispatchFixture(t)
			before := string(store.run.Checkpoint)
			tc.edit(&call, &facts)
			if err := runtime.ControlBatchWithDispatch(store.run, call, facts); !errors.Is(err, ErrConflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
				t.Fatal("rejected proposal leaked effects")
			}
		})
	}
}

func TestBatchDispatchAuthorizationAndRollback(t *testing.T) {
	for _, field := range []string{"user", "run", "revision", "calls", "callIndex", "piToolBatchTaskId", "commit"} {
		t.Run(field, func(t *testing.T) {
			runtime, store, runner, call, facts := dispatchFixture(t)
			baseline := store.run
			switch field {
			case "user":
				store.run.UserID = "other"
			case "run":
				store.run.RunID = "other"
			case "revision":
				store.run.Revision++
			case "commit":
				store.failCommit = errors.New("commit refused")
			default:
				var changed map[string]json.RawMessage
				json.Unmarshal(store.run.Checkpoint, &changed)
				changed[field] = json.RawMessage(`"concurrent"`)
				store.run.Checkpoint, _ = json.Marshal(changed)
			}
			before := string(store.run.Checkpoint)
			if err := runtime.ControlBatchWithDispatch(baseline, call, facts); err == nil {
				t.Fatal("expected rejection")
			}
			if string(store.run.Checkpoint) != before || len(store.commits) != 0 || runner.starts != 0 {
				t.Fatal("failure published attachment or batch transition")
			}
		})
	}
}

func TestBatchDispatchCannotRewritePersistedCallBody(t *testing.T) {
	runtime, store, runner, call, facts := dispatchFixture(t)
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	before := string(store.run.Checkpoint)
	call.Function.Arguments = `{"action":"status"}`
	raw, _ := json.Marshal([]Call{call})
	facts.Calls = raw
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected body conflict, got %v", err)
	}
	if string(store.run.Checkpoint) != before || len(store.commits) != 1 || runner.starts != 1 {
		t.Fatal("same ID with different body leaked effects")
	}
}

func TestBatchDispatchFieldsRemainOutsideGeneralOwnership(t *testing.T) {
	for _, key := range []string{"calls", "callIndex", "piToolBatchTaskId"} {
		if contains(ownedFields, key) {
			t.Fatalf("dispatch field %s acquired general ownership", key)
		}
	}
}

func TestBatchDispatchPreservesPersistedUnknownFields(t *testing.T) {
	runtime, store, _, call, facts := dispatchFixture(t)
	if err := runtime.ControlBatchWithDispatch(store.run, call, facts); err != nil {
		t.Fatal(err)
	}
	typed, _ := json.Marshal([]Call{call})
	facts.Calls = typed
	changes, err := dispatchChanges(store.run.Checkpoint, facts, call)
	if err != nil {
		t.Fatal(err)
	}
	var calls []map[string]json.RawMessage
	if err := json.Unmarshal(changes[0].After, &calls); err != nil {
		t.Fatal(err)
	}
	var function map[string]json.RawMessage
	json.Unmarshal(calls[0]["function"], &function)
	if string(function["future"]) != "9007199254740993" || string(calls[0]["future"]) != `{"enabled":true}` {
		t.Fatal("typed proposal erased persisted unknown call fields")
	}
}

