package pi

import (
	"encoding/json"
	"strings"
	"testing"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
)

func compactionOwnerRules() CompactionRules {
	return CompactionRules{KeepPairs: 0, IsTransient: func(string) bool { return false }}
}

func compactionOwnerRows() []EntryRow {
	return []EntryRow{
		{EntryID: "u1", EntryJSON: `{"type":"message","id":"u1","message":{"role":"user","content":"hello"}}`},
		{EntryID: "a1", ParentID: "u1", EntryJSON: `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":"hi"}}`},
	}
}

func compactionOwnerStartFacts() CompactionStartOperationFacts {
	return CompactionStartOperationFacts{RunID: "run-1",
		Input:               CompactionStart{SessionRevision: 3, ActiveLeafID: "a1", Reason: "threshold", TokensBefore: 24000},
		KeepRecentTokens:    0,
		SummaryOutputTokens: 512,
		Rules:               compactionOwnerRules(),
		Limit:               4,
		Checkpoint:          agentruntime.Checkpoint{Raw: json.RawMessage(`{"canonical":{"messages":[]}}`)},
	}
}

func compactionOwnerSession() CompactionSession {
	return CompactionSession{ID: "s1", ActiveRunID: "run-1", ActiveLeafID: "a1", Revision: 3}
}

func TestCompactionStartOwnerOrdersPrepareEventSave(t *testing.T) {
	var order []string
	var patch CompactionStartPatch
	var event CompactionRequestedEvent
	facts := compactionOwnerStartFacts()
	view, err := CompactionStartOwner{Facts: facts, Ports: CompactionStartOperationPorts{
		LoadSession: func() (CompactionSession, []EntryRow, error) {
			order = append(order, "load")
			return compactionOwnerSession(), compactionOwnerRows(), nil
		},
		Interjection: func(CompactionMessageView) bool { order = append(order, "interjection"); return false },
		Fallback: func(_ agentruntime.Checkpoint, messages json.RawMessage) (agentcontext.Checkpoint, error) {
			order = append(order, "fallback")
			var decoded []json.RawMessage
			if err := json.Unmarshal(messages, &decoded); err != nil || len(decoded) != 2 {
				t.Fatalf("fallback messages = %s, %v", messages, err)
			}
			return agentcontext.Checkpoint{Version: agentcontext.Version, HistorySummary: "fallback"}, nil
		},
		Prepare: func(value CompactionStartPatch) error { order = append(order, "prepare"); patch = value; return nil },
		Event:   func(value CompactionRequestedEvent) error { order = append(order, "event"); event = value; return nil },
		Save:    func() error { order = append(order, "save"); return nil },
		View: func(operationID string) (*CompactionView, error) {
			order = append(order, "view")
			if operationID != patch.OperationID {
				t.Fatalf("view operation = %q, patch = %q", operationID, patch.OperationID)
			}
			return &CompactionView{OperationID: operationID, Status: "requested"}, nil
		},
	}}.Run()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"load", "interjection", "interjection", "fallback", "prepare", "event", "save", "view"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("start order = %v, want %v", order, want)
	}
	if view.Status != "requested" || event.Engine != "fallback" || event.NativeFallback != "preparation_unavailable" || event.OperationID != patch.OperationID {
		t.Fatalf("view = %+v, event = %+v", view, event)
	}
	if patch.Native != nil || len(patch.Messages) == 0 {
		t.Fatalf("patch native = %v, messages = %s", patch.Native, patch.Messages)
	}
	var checkpoint struct {
		ContextCompaction struct {
			OperationID string                   `json:"piOperationId"`
			Fallback    *agentcontext.Checkpoint `json:"piFallbackCheckpoint"`
		} `json:"contextCompaction"`
	}
	if err := json.Unmarshal(patch.Checkpoint.Raw, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if checkpoint.ContextCompaction.OperationID != patch.OperationID || checkpoint.ContextCompaction.Fallback == nil {
		t.Fatalf("checkpoint request = %+v", checkpoint.ContextCompaction)
	}
}

func TestCompactionStartOwnerSelectsNativePreparation(t *testing.T) {
	facts := compactionOwnerStartFacts()
	facts.Input.Preparation = json.RawMessage(`{"protocolVersion":"` + PreparationProtocol + `","firstKeptEntryId":"a1","tokensBefore":24000,"isSplitTurn":false,"messagesToSummarizeCount":1,"turnPrefixMessagesCount":0,"previousSummary":"","fileOps":{"read":[],"written":[],"edited":[]}}`)
	var patch CompactionStartPatch
	var event CompactionRequestedEvent
	_, err := CompactionStartOwner{Facts: facts, Ports: CompactionStartOperationPorts{
		LoadSession: func() (CompactionSession, []EntryRow, error) {
			return compactionOwnerSession(), compactionOwnerRows(), nil
		},
		Interjection: func(CompactionMessageView) bool { return false },
		Fallback: func(agentruntime.Checkpoint, json.RawMessage) (agentcontext.Checkpoint, error) {
			t.Fatal("used the deterministic fallback for a valid native preparation")
			return agentcontext.Checkpoint{}, nil
		},
		Prepare: func(value CompactionStartPatch) error { patch = value; return nil },
		Event:   func(value CompactionRequestedEvent) error { event = value; return nil },
		Save:    func() error { return nil },
		View: func(operationID string) (*CompactionView, error) {
			return &CompactionView{OperationID: operationID, Status: "prepared"}, nil
		},
	}}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if patch.Native == nil || patch.NativeFallback != "" || event.Engine != "pi-native" || patch.Native.PreparationDigest == "" {
		t.Fatalf("native patch = %+v, event = %+v", patch, event)
	}
}

func TestCompactionStartOwnerReplaysCommittedEntry(t *testing.T) {
	facts := compactionOwnerStartFacts()
	branch, err := ActiveCompactionBranch(compactionOwnerRows(), "a1")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := CompactionSourceForBranch(branch, "a1", 0, compactionOwnerRules())
	if err != nil {
		t.Fatal(err)
	}
	var source struct{ SourceDigest string }
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	operationID := CompactionOperationID("s1", "run-1", facts.Input, source.SourceDigest)
	entryJSON := `{"type":"compaction","id":"c1","parentId":"elsewhere","details":{"protocolVersion":"` + CompactionProtocol + `","operationId":"` + operationID + `"}}`
	entries := append(compactionOwnerRows(), EntryRow{EntryID: "c1", ParentID: "elsewhere", EntryJSON: entryJSON})
	prepared := false
	view, err := CompactionStartOwner{Facts: facts, Ports: CompactionStartOperationPorts{
		LoadSession:  func() (CompactionSession, []EntryRow, error) { return compactionOwnerSession(), entries, nil },
		Interjection: func(CompactionMessageView) bool { t.Fatal("tagged interjection during replay"); return false },
		Fallback: func(agentruntime.Checkpoint, json.RawMessage) (agentcontext.Checkpoint, error) {
			t.Fatal("built fallback during replay")
			return agentcontext.Checkpoint{}, nil
		},
		Prepare: func(CompactionStartPatch) error { prepared = true; return nil },
		Event:   func(CompactionRequestedEvent) error { t.Fatal("recorded event during replay"); return nil },
		Save:    func() error { t.Fatal("saved during replay"); return nil },
		View:    func(string) (*CompactionView, error) { t.Fatal("viewed through host during replay"); return nil, nil },
	}}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if prepared || view.Status != "committed" || view.OperationID != operationID {
		t.Fatalf("replay prepared = %v, view = %+v", prepared, view)
	}
}

func TestCompactionStartOwnerGateRejectsChangedSession(t *testing.T) {
	facts := compactionOwnerStartFacts()
	var order []string
	_, err := CompactionStartOwner{Facts: facts, Ports: CompactionStartOperationPorts{
		LoadSession: func() (CompactionSession, []EntryRow, error) {
			session := compactionOwnerSession()
			session.Revision = 4
			return session, compactionOwnerRows(), nil
		},
		Interjection: func(CompactionMessageView) bool { order = append(order, "interjection"); return false },
		Fallback: func(agentruntime.Checkpoint, json.RawMessage) (agentcontext.Checkpoint, error) {
			order = append(order, "fallback")
			return agentcontext.Checkpoint{}, nil
		},
		Prepare: func(CompactionStartPatch) error { order = append(order, "prepare"); return nil },
		Event:   func(CompactionRequestedEvent) error { order = append(order, "event"); return nil },
		Save:    func() error { order = append(order, "save"); return nil },
		View:    func(string) (*CompactionView, error) { order = append(order, "view"); return nil, nil },
	}}.Run()
	if err == nil {
		t.Fatal("accepted a changed session revision")
	}
	if len(order) != 0 {
		t.Fatalf("stages after gate rejection = %v", order)
	}
}

func TestCompactionOperationOwnersFailClosed(t *testing.T) {
	if _, err := (CompactionStartOwner{}).Run(); err != ErrOwnerUnavailable {
		t.Fatalf("start ports = %v", err)
	}
	if _, err := (CompactionCommitOwner{}).Run(); err != ErrOwnerUnavailable {
		t.Fatalf("commit ports = %v", err)
	}
	if _, err := (NativeModelOwner{}).Run(); err != ErrOwnerUnavailable {
		t.Fatalf("native model ports = %v", err)
	}
	if _, err := (NativeFinishOwner{}).Run(); err != ErrOwnerUnavailable {
		t.Fatalf("native finish ports = %v", err)
	}
}

func compactionCommitFixture(t *testing.T, summary string) (CompactionCommitRequest, CompactionBoundary, agentcontext.Checkpoint) {
	t.Helper()
	checkpoint := agentcontext.Checkpoint{Version: agentcontext.Version, HistorySummary: summary}
	framed, err := agentcontext.Frame(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	parent := "leaf"
	details := CompactionDetails{ProtocolVersion: CompactionProtocol, OperationID: "op-1", SourceDigest: "source", CheckpointDigest: textDigest(framed)}
	entry := CompactionCommitEntry{Type: "compaction", ID: "c1", ParentID: &parent, Summary: framed, FirstKeptEntryID: "keep", TokensBefore: 100}
	if entry.Details, err = json.Marshal(details); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	boundary := CompactionBoundary{OperationID: "op-1", SourceLeafID: parent, FirstKeptEntryID: "keep", SourceDigest: "source", SessionRevision: 3, TokensBefore: 100}
	return CompactionCommitRequest{SessionRevision: 3, Entry: raw}, boundary, checkpoint
}

func compactionCommitTestPorts(t *testing.T, order *[]string, boundary CompactionBoundary, checkpoint agentcontext.Checkpoint) CompactionCommitOperationPorts {
	session := CompactionSession{ID: "s1", ActiveRunID: "run-1", ActiveLeafID: boundary.SourceLeafID, Revision: boundary.SessionRevision}
	return CompactionCommitOperationPorts{
		Session: func() (CompactionSession, []EntryRow, error) {
			*order = append(*order, "session")
			return session, nil, nil
		},
		Mutate: func(fn func() error) error { *order = append(*order, "mutate"); return fn() },
		Boundary: func() (*CompactionBoundary, error) {
			*order = append(*order, "boundary")
			return &boundary, nil
		},
		Expected: func(CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error) {
			*order = append(*order, "expected")
			return checkpoint, "fallback", "", nil
		},
		ReloadSession: func() (CompactionSession, error) {
			*order = append(*order, "reload")
			return session, nil
		},
		Append: func(_ CompactionSession, _ CompactionCommitEntry, raw json.RawMessage) (int64, error) {
			*order = append(*order, "append")
			if len(raw) == 0 {
				t.Fatal("append dropped the worker entry")
			}
			return 4, nil
		},
		Apply: func(agentcontext.Checkpoint, string, string) error {
			*order = append(*order, "apply")
			return nil
		},
		Event: func(CompactionCommitEvent) { *order = append(*order, "event") },
	}
}

func TestCompactionCommitOwnerRunsStagesInsideMutation(t *testing.T) {
	input, boundary, checkpoint := compactionCommitFixture(t, "history")
	var order []string
	outcome, err := CompactionCommitOwner{Facts: CompactionCommitOperationFacts{RunID: "run-1", OperationID: "op-1", Input: input},
		Ports: compactionCommitTestPorts(t, &order, boundary, checkpoint)}.Run()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"session", "mutate", "boundary", "expected", "reload", "append", "apply", "event"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("commit order = %v, want %v", order, want)
	}
	if outcome.Replayed || outcome.Revision != 4 {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestCompactionCommitOwnerReplaySkipsTransaction(t *testing.T) {
	input, boundary, checkpoint := compactionCommitFixture(t, "history")
	var order []string
	ports := compactionCommitTestPorts(t, &order, boundary, checkpoint)
	ports.Session = func() (CompactionSession, []EntryRow, error) {
		session := CompactionSession{ID: "s1", ActiveRunID: "run-1", ActiveLeafID: boundary.SourceLeafID, Revision: 7}
		return session, []EntryRow{{EntryID: "c1", ParentID: boundary.SourceLeafID, EntryJSON: string(input.Entry)}}, nil
	}
	ports.Mutate = func(func() error) error { t.Fatal("opened the transaction on replay"); return nil }
	outcome, err := CompactionCommitOwner{Facts: CompactionCommitOperationFacts{RunID: "run-1", OperationID: "op-1", Input: input}, Ports: ports}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Replayed || outcome.Revision != 7 || len(order) != 0 {
		t.Fatalf("replay outcome = %+v, stages = %v", outcome, order)
	}
	other, _, _ := compactionCommitFixture(t, "different history")
	outcome, err = CompactionCommitOwner{Facts: CompactionCommitOperationFacts{RunID: "run-1", OperationID: "op-1", Input: other}, Ports: ports}.Run()
	if err == nil || outcome.Replayed {
		t.Fatalf("accepted a different retry: %+v, %v", outcome, err)
	}
}

func TestNativeModelOwnerPlansAndReadsTask(t *testing.T) {
	native := &NativeCompaction{MaxTokens: 512, Preparation: rawMessage(t, NativePreparation{ProtocolVersion: CompactionProtocol}), Calls: map[string]NativeCall{}}
	boundary := &CompactionBoundary{OperationID: "op-1", SourceLeafID: "leaf", SessionRevision: 2}
	var plan NativeTaskPlan
	view, err := NativeModelOwner{
		Facts: NativeModelOperationFacts{RunID: "run-1", OperationID: "op-1", Boundary: boundary, Native: native,
			Input:     NativeModelRequest{CallID: "history", SystemPrompt: "sys", Prompt: "prompt", MaxTokens: 128},
			Selection: NativeModelSelection{ChannelID: "ch", ChannelModelKey: "mk", Model: "m"},
			ProjectID: "proj", Model: "m", LogicalModelID: "lm"},
		Ports: NativeModelOperationPorts{
			LoadSession: func() (CompactionSession, error) {
				return CompactionSession{ActiveRunID: "run-1", ActiveLeafID: "leaf", Revision: 2}, nil
			},
			Read: func(id string) (NativeTask, error) {
				return NativeTask{ID: id, Status: "succeeded", Result: json.RawMessage(`{"text":"summary","stopReason":"stop"}`)}, nil
			},
			Enqueue: func(value NativeTaskPlan) (NativeCall, error) {
				plan = value
				return NativeCall{Fingerprint: "fp", TaskID: "task-1"}, nil
			},
		},
	}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "succeeded" || view.TaskID != "task-1" || string(view.Result) == "" {
		t.Fatalf("view = %+v", view)
	}
	if plan.Operation != agentcontext.CompactionOperation || plan.ProjectID != "proj" || plan.Prompt != "prompt" || plan.Model != "m" || plan.LogicalModelID != "lm" {
		t.Fatalf("plan = %+v", plan)
	}
	if !strings.Contains(string(plan.Input), `"systemPrompt":"sys"`) || !strings.Contains(string(plan.Input), `"channelId":"ch"`) {
		t.Fatalf("plan input = %s", plan.Input)
	}
}

func TestNativeModelOwnerRejectsChangedSessionBeforeEnqueue(t *testing.T) {
	native := &NativeCompaction{MaxTokens: 512, Preparation: rawMessage(t, NativePreparation{ProtocolVersion: CompactionProtocol}), Calls: map[string]NativeCall{}}
	enqueued := false
	_, err := NativeModelOwner{
		Facts: NativeModelOperationFacts{RunID: "run-1", OperationID: "op-1",
			Boundary: &CompactionBoundary{OperationID: "op-1", SourceLeafID: "leaf", SessionRevision: 2}, Native: native,
			Input: NativeModelRequest{CallID: "history", SystemPrompt: "sys", Prompt: "prompt", MaxTokens: 128}},
		Ports: NativeModelOperationPorts{
			LoadSession: func() (CompactionSession, error) {
				return CompactionSession{ActiveRunID: "run-1", ActiveLeafID: "leaf", Revision: 3}, nil
			},
			Read:    func(string) (NativeTask, error) { t.Fatal("read after stale session"); return NativeTask{}, nil },
			Enqueue: func(NativeTaskPlan) (NativeCall, error) { enqueued = true; return NativeCall{}, nil },
		},
	}.Run()
	if err == nil || enqueued {
		t.Fatalf("stale session accepted: enqueued = %v, err = %v", enqueued, err)
	}
}

func nativeFinishOwnerFacts(t *testing.T, input NativeComplete) (NativeFinishOperationFacts, *NativeCompaction) {
	t.Helper()
	native := &NativeCompaction{Preparation: rawMessage(t, NativePreparation{ProtocolVersion: CompactionProtocol}),
		Calls: map[string]NativeCall{"history": {Fingerprint: "fp", TaskID: "task-1"}}}
	return NativeFinishOperationFacts{RunID: "run-1", OperationID: "op-1",
		Boundary: &CompactionBoundary{OperationID: "op-1", SourceLeafID: "leaf", SessionRevision: 2},
		Native:   native, Input: input, TurnCount: 3, UserPrompt: "prompt"}, native
}

func TestNativeFinishOwnerBuildsNativeCheckpoint(t *testing.T) {
	facts, native := nativeFinishOwnerFacts(t, NativeComplete{Summary: "summary"})
	saved := 0
	view, err := NativeFinishOwner{Facts: facts, Ports: NativeFinishOperationPorts{
		LoadSession: func() (CompactionSession, error) {
			return CompactionSession{ActiveRunID: "run-1", ActiveLeafID: "leaf", Revision: 2}, nil
		},
		Read: func(id string) (NativeTask, error) {
			return NativeTask{ID: id, Status: "succeeded", Result: json.RawMessage(`{"text":"summary","stopReason":"stop"}`)}, nil
		},
		Fallback: func() agentcontext.Checkpoint {
			return agentcontext.Checkpoint{Version: agentcontext.Version, HistorySummary: "fallback"}
		},
		Bound: func(checkpoint agentcontext.Checkpoint) agentcontext.Checkpoint { return checkpoint },
		Save:  func() error { saved++; return nil },
	}}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if saved != 1 || native.Checkpoint == nil || native.Mode != "pi-native" {
		t.Fatalf("saved = %d, native = %+v", saved, native)
	}
	if native.Checkpoint.HistorySummary != "summary" || native.Checkpoint.ScriptDesign != "prompt" || native.Checkpoint.CompactedTurnCount != 3 {
		t.Fatalf("checkpoint = %+v", *native.Checkpoint)
	}
	if view.Mode != "pi-native" || view.Status != "succeeded" || view.Fallback {
		t.Fatalf("view = %+v", view)
	}
}

func TestNativeFinishOwnerFallsBackWhenSummaryFailed(t *testing.T) {
	facts, native := nativeFinishOwnerFacts(t, NativeComplete{Fallback: true})
	view, err := NativeFinishOwner{Facts: facts, Ports: NativeFinishOperationPorts{
		LoadSession: func() (CompactionSession, error) {
			return CompactionSession{ActiveRunID: "run-1", ActiveLeafID: "leaf", Revision: 2}, nil
		},
		Read: func(id string) (NativeTask, error) {
			return NativeTask{ID: id, Status: "failed", Result: json.RawMessage(`{"error":"boom"}`)}, nil
		},
		Fallback: func() agentcontext.Checkpoint {
			return agentcontext.Checkpoint{Version: agentcontext.Version, HistorySummary: "fallback"}
		},
		Bound: func(checkpoint agentcontext.Checkpoint) agentcontext.Checkpoint { return checkpoint },
		Save:  func() error { return nil },
	}}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if native.Mode != "fallback" || !view.Fallback || view.Mode != "fallback" || view.Status != "succeeded" {
		t.Fatalf("native = %+v, view = %+v", native, view)
	}
}
