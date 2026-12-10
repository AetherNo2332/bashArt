package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func checkpointRecordingPorts(order *[]string) CheckpointCommitPorts {
	mark := func(name string) func() error { return func() error { *order = append(*order, name); return nil } }
	return CheckpointCommitPorts{
		Apply: mark("apply"), AcknowledgeInterjections: mark("ack"), Save: mark("save"),
		AppendTranscript: func() { *order = append(*order, "transcript") }, Publish: mark("publish"), AppendSession: mark("session"),
		DeliveredInterjections: func() ([]string, error) { *order = append(*order, "delivered"); return []string{"i1"}, nil },
	}
}

func TestCommitMessageOwnerStagesStayOrdered(t *testing.T) {
	var order []string
	input := MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"assistant","text":"ok"}`)}
	if err := CommitMessage(input, nil, checkpointRecordingPorts(&order)); err != nil {
		t.Fatal(err)
	}
	want := []string{"apply", "ack", "save", "transcript", "publish", "session"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("stages = %v, want %v", order, want)
	}
}

func TestCommitMessageOwnerFailureRetainsChainAndStops(t *testing.T) {
	cause := errors.New("CAS rejected")
	var order []string
	ports := checkpointRecordingPorts(&order)
	ports.Save = func() error { order = append(order, "save"); return fmt.Errorf("save checkpoint: %w", cause) }
	err := CommitMessage(MessageCheckpoint{Sequence: 1}, nil, ports)
	if !errors.Is(err, cause) {
		t.Fatalf("error chain = %v", err)
	}
	if !reflect.DeepEqual(order, []string{"apply", "ack", "save"}) {
		t.Fatalf("stages after failure = %v", order)
	}
}

func TestCommitMessageOwnerReplayDoesNotApplyAgain(t *testing.T) {
	var order []string
	input := MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"text":"hello","role":"user"}`), InterjectionIDs: []string{"i1"}}
	records := []CheckpointRecord{{Sequence: 1, Message: json.RawMessage(`{"role":"user","text":"hello"}`)}}
	if err := CommitMessage(input, records, checkpointRecordingPorts(&order)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"delivered", "session"}) {
		t.Fatalf("replay stages = %v", order)
	}
	order = nil
	input.InterjectionIDs = []string{"not-delivered"}
	if err := CommitMessage(input, records, checkpointRecordingPorts(&order)); err == nil {
		t.Fatal("accepted stale interjection retry")
	}
	if !reflect.DeepEqual(order, []string{"delivered"}) {
		t.Fatalf("rejected replay stages = %v", order)
	}
}

func TestCheckpointOutcomeOwnerCancellationWinsRace(t *testing.T) {
	cause := errors.New("revision conflict")
	outcome, err := CommitCheckpointOutcome(CheckpointOutcomePorts{
		Lease:                func() (string, bool, error) { return "running", false, nil },
		Commit:               func() (int64, error) { return 0, cause },
		TerminalAfterFailure: func() (string, bool) { return "cancelled", true },
	})
	if err != nil || outcome.Saved || !outcome.Terminated || outcome.Status != "cancelled" {
		t.Fatalf("outcome = %+v, err = %v", outcome, err)
	}
	_, err = CommitCheckpointOutcome(CheckpointOutcomePorts{
		Lease:                func() (string, bool, error) { return "", false, fmt.Errorf("lease: %w", cause) },
		Commit:               func() (int64, error) { t.Fatal("commit after lease failure"); return 0, nil },
		TerminalAfterFailure: func() (string, bool) { return "", false },
	})
	if !errors.Is(err, cause) {
		t.Fatalf("lease error chain = %v", err)
	}
}

func TestNativeReadOwnerRejectsAmbiguousAliasAndDuplicateResult(t *testing.T) {
	skills := []NativeSkillReadView{{ID: "a", Name: "same", NativeName: "unique-a", TextPaths: []string{"SKILL.md"}}, {ID: "b", Name: "same", NativeName: "unique-b"}}
	if NativeReadAlias(skills, "same") != -1 || NativeReadAlias(skills, "unique-a") != 0 {
		t.Fatal("alias uniqueness changed")
	}
	normalize := func(path string) (string, error) { return path, nil }
	selection, err := NativeReadFile(skills, json.RawMessage(`{"path":"skills/unique-a/SKILL.md"}`), true, normalize)
	if err != nil || selection.Index != 0 || selection.Path != "SKILL.md" {
		t.Fatalf("selection = %+v, %v", selection, err)
	}
	messages := []json.RawMessage{json.RawMessage(`{"role":"toolResult","toolCallId":"call"}`)}
	_, err = NativeReadCheckpointCall(messages, "call", func(json.RawMessage) (NativeReadSelection, error) {
		t.Fatal("resolved already checkpointed read")
		return NativeReadSelection{}, nil
	})
	if err == nil {
		t.Fatal("accepted duplicate native read result")
	}
}
