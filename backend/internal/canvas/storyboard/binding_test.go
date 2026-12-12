package storyboard

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func bindingInput() CanvasBinding {
	return CanvasBinding{
		OwnerID: "user-a", CanvasID: "canvas-a", Epoch: "epoch-1", ActorID: "user-a",
		ClientID: "client", OperationID: "op-1", TargetNodeID: "board", Mode: "image",
		Consumer:  ConsumerRef{Kind: string(Consumer), RowID: "row-1", Field: "imageNodeId", OutputNodeID: "node-1"},
		CreatedAt: time.Unix(100, 0),
	}
}

func TestTargetForCanvas(t *testing.T) {
	target := TargetForCanvas(" canvas-a ")
	if target.Kind != KindCanvas || target.ID != "canvas-a" || !target.Valid() {
		t.Fatalf("unexpected target: %#v", target)
	}
	if TargetForCanvas("").Valid() {
		t.Fatal("blank canvas target is valid")
	}
}

func TestNewCanvasTaskBindingRequiredFields(t *testing.T) {
	in := bindingInput()
	in.TaskID = "task-1"
	if _, err := NewCanvasTaskBinding(in); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*CanvasBinding){
		"task":   func(b *CanvasBinding) { b.TaskID = " " },
		"owner":  func(b *CanvasBinding) { b.OwnerID = "" },
		"canvas": func(b *CanvasBinding) { b.CanvasID = " " },
		"epoch":  func(b *CanvasBinding) { b.Epoch = "" },
		"clock":  func(b *CanvasBinding) { b.CreatedAt = time.Time{} },
	} {
		in := bindingInput()
		in.TaskID = "task-1"
		mutate(&in)
		if _, err := NewCanvasTaskBinding(in); err == nil {
			t.Fatalf("%s missing accepted", name)
		}
	}
}

func TestNewCanvasTaskBindingSerializesConsumer(t *testing.T) {
	in := bindingInput()
	in.TaskID = "task-1"
	binding, err := NewCanvasTaskBinding(in)
	if err != nil {
		t.Fatal(err)
	}
	if binding.TaskID != "task-1" || binding.CanvasID != "canvas-a" || binding.Epoch != "epoch-1" || binding.TargetNodeID != "board" {
		t.Fatalf("unexpected binding: %#v", binding)
	}
	var consumer ConsumerRef
	if err := json.Unmarshal([]byte(binding.ConsumerJSON), &consumer); err != nil {
		t.Fatal(err)
	}
	if consumer.Kind != string(Consumer) || consumer.RowID != "row-1" || consumer.OutputNodeID != "node-1" {
		t.Fatalf("unexpected consumer: %#v", consumer)
	}
}

func TestNewCanvasTaskBindingForTaskFailsClosedAcrossUsers(t *testing.T) {
	taskRow := &model.Task{ID: "task-1", UserID: "user-a"}
	in := bindingInput()
	if _, err := NewCanvasTaskBindingForTask(taskRow, "user-b", in); !errors.Is(err, ErrBindingOwnerMismatch) {
		t.Fatalf("cross-user binding accepted: %v", err)
	}
	if _, err := NewCanvasTaskBindingForTask(taskRow, "", in); !errors.Is(err, ErrBindingOwnerMismatch) {
		t.Fatalf("empty owner accepted: %v", err)
	}
	if _, err := NewCanvasTaskBindingForTask(nil, "user-a", in); !errors.Is(err, ErrBindingTask) {
		t.Fatalf("nil task accepted: %v", err)
	}
	if _, err := NewCanvasTaskBindingForTask(&model.Task{ID: "task-1"}, "user-a", in); !errors.Is(err, ErrBindingOwnerMismatch) {
		t.Fatalf("task without owner accepted: %v", err)
	}
	binding, err := NewCanvasTaskBindingForTask(taskRow, "user-a", in)
	if err != nil {
		t.Fatal(err)
	}
	if binding.TaskID != "task-1" || binding.OwnerID != "user-a" {
		t.Fatalf("unexpected binding: %#v", binding)
	}
	// A request body cannot override the persisted task identity.
	in.TaskID = "forged"
	binding, err = NewCanvasTaskBindingForTask(taskRow, "user-a", in)
	if err != nil || binding.TaskID != "task-1" {
		t.Fatalf("task id forged: %#v %v", binding, err)
	}
}
