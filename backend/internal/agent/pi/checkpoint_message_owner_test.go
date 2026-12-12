package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func messageCheckpointPorts(order *[]string, revision int64) MessageCheckpointPorts {
	mark := func(name string) func() error {
		return func() error { *order = append(*order, name); return nil }
	}
	return MessageCheckpointPorts{
		Mutate: func(run func() error) error {
			*order = append(*order, "mutate")
			return run()
		},
		Records: func() ([]CheckpointRecord, error) {
			*order = append(*order, "records")
			return nil, nil
		},
		Apply:                    func(CheckpointCommitPlan) error { return mark("apply")() },
		AcknowledgeInterjections: func(CheckpointCommitPlan) error { return mark("ack")() },
		Save:                     mark("save"),
		AppendTranscript:         func(CheckpointCommitPlan) { *order = append(*order, "transcript") },
		Publish:                  func(CheckpointCommitPlan) error { return mark("publish")() },
		AppendSession: func(CheckpointSessionAppend) (int64, error) {
			*order = append(*order, "session")
			return revision, nil
		},
		DeliveredInterjections: func() ([]string, error) {
			*order = append(*order, "delivered")
			return nil, nil
		},
	}
}

func TestMessageCheckpointOwnerRunsStagesInOrder(t *testing.T) {
	var order []string
	owner := MessageCheckpointOwner{
		Input: MessageCheckpoint{
			Sequence: 1, Message: json.RawMessage(`{"role":"assistant","text":"ok"}`),
			SessionRevision: 2, ActiveLeafID: "leaf", SessionEntries: []json.RawMessage{json.RawMessage(`{"id":"e1"}`)},
		},
		Ports: messageCheckpointPorts(&order, 7),
	}
	result, err := owner.Run()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mutate", "records", "apply", "ack", "save", "transcript", "publish", "session"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("stages = %v, want %v", order, want)
	}
	if result.Revision != 7 || result.Plan.AssistantText != "ok" || len(result.Plan.SessionEntries) != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestMessageCheckpointOwnerStopsAfterFailure(t *testing.T) {
	cause := errors.New("CAS rejected")
	var order []string
	ports := messageCheckpointPorts(&order, 7)
	ports.Save = func() error { order = append(order, "save"); return fmt.Errorf("save checkpoint: %w", cause) }
	_, err := (MessageCheckpointOwner{Input: MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"user","content":"hi"}`)}, Ports: ports}).Run()
	if !errors.Is(err, cause) {
		t.Fatalf("error chain = %v", err)
	}
	if !reflect.DeepEqual(order, []string{"mutate", "records", "apply", "ack", "save"}) {
		t.Fatalf("stages = %v", order)
	}
}

func TestMessageCheckpointOwnerRejectsInvalidBeforeMutation(t *testing.T) {
	var order []string
	_, err := (MessageCheckpointOwner{
		Input: MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"developer"}`)},
		Ports: messageCheckpointPorts(&order, 1),
	}).Run()
	if err == nil || len(order) != 0 {
		t.Fatalf("err=%v stages=%v", err, order)
	}
	var ports MessageCheckpointPorts
	ports.Mutate = func(run func() error) error {
		t.Fatal("mutation ran without complete ports")
		return run()
	}
	_, err = (MessageCheckpointOwner{
		Input: MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"user"}`)},
		Ports: ports,
	}).Run()
	if !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("missing ports error = %v", err)
	}
}

func TestMessageCheckpointOwnerReplayVerifiesInterjections(t *testing.T) {
	message := json.RawMessage(`{"role":"user","content":"hello"}`)
	records := []CheckpointRecord{{Sequence: 1, Message: message}}
	var order []string
	ports := messageCheckpointPorts(&order, 2)
	ports.Records = func() ([]CheckpointRecord, error) { return records, nil }
	ports.DeliveredInterjections = func() ([]string, error) {
		order = append(order, "delivered")
		return []string{"other"}, nil
	}
	_, err := (MessageCheckpointOwner{
		Input: MessageCheckpoint{Sequence: 1, Message: message, InterjectionIDs: []string{"i1"}},
		Ports: ports,
	}).Run()
	if err == nil {
		t.Fatal("accepted a replay whose interjection was not delivered")
	}
	ports.DeliveredInterjections = func() ([]string, error) {
		order = append(order, "delivered")
		return []string{"i1"}, nil
	}
	if _, err := (MessageCheckpointOwner{
		Input: MessageCheckpoint{Sequence: 1, Message: message, InterjectionIDs: []string{"i1"}},
		Ports: ports,
	}).Run(); err != nil {
		t.Fatal(err)
	}
}

func TestMessageCheckpointOwnerReplaySkipsApplyAndPublish(t *testing.T) {
	var order []string
	message := json.RawMessage(`{"role":"user","content":"hello"}`)
	ports := messageCheckpointPorts(&order, 4)
	ports.Records = func() ([]CheckpointRecord, error) {
		order = append(order, "records")
		return []CheckpointRecord{{Sequence: 1, Message: message}}, nil
	}
	result, err := (MessageCheckpointOwner{
		Input: MessageCheckpoint{Sequence: 1, Message: message, SessionRevision: 1, SessionEntries: []json.RawMessage{json.RawMessage(`{"id":"e1"}`)}},
		Ports: ports,
	}).Run()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"mutate", "records", "session"}) {
		t.Fatalf("replay stages = %v", order)
	}
	if result.Revision != 4 {
		t.Fatalf("replay revision = %d", result.Revision)
	}
}
