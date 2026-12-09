package canvasruntime

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/kernel"
)

func TestToolSharedFieldErrorChain(t *testing.T) {
	err := cloudAgentFieldError("model", "capability_mismatch", "原始模型错误")
	var field *FieldArgumentError
	var argument *ArgumentError
	var app *kernel.AppError
	if !errors.As(err, &field) || field.Field != "model" || field.Issue != "capability_mismatch" {
		t.Fatalf("field error lost: %#v", err)
	}
	if !errors.As(err, &argument) || !errors.As(err, &app) {
		t.Fatalf("argument or app error lost: %#v", err)
	}
	if errors.Unwrap(field) != argument || errors.Unwrap(argument) != app {
		t.Fatal("field -> argument -> app direct error chain changed")
	}
	if app.Status != 400 || app.Code != 400 || app.Message != "原始模型错误" {
		t.Fatalf("app error payload changed: %#v", app)
	}
	if err.Error() != "原始模型错误" {
		t.Fatalf("error text changed: %q", err.Error())
	}
}

func TestToolSharedErrorConstructorsPreserveCause(t *testing.T) {
	cause := errors.New("original cause")
	argument := NewArgumentError(cause)
	field := NewFieldArgumentError(argument, "ops", "required")
	admission := NewCallAdmissionError(cause, cloudAgentAdmissionSingleWrite, "tool")
	version := NewMediaVersionError("media_version_loading", cause)
	media := NewMediaAdmissionError("new_version_required", "node-1", "task-1", cause)
	for name, err := range map[string]error{
		"argument":  argument,
		"field":     field,
		"admission": admission,
		"version":   version,
		"media":     media,
	} {
		t.Run(name, func(t *testing.T) {
			if !errors.Is(fmt.Errorf("outer: %w", err), cause) || err.Error() != cause.Error() {
				t.Fatalf("original cause or text lost: %v", err)
			}
		})
	}
	if errors.Unwrap(field) != argument || errors.Unwrap(argument) != cause {
		t.Fatal("constructor rewrote caller-supplied direct causes")
	}
	if admission.Admission != cloudAgentAdmissionSingleWrite || admission.Field != "tool" {
		t.Fatalf("admission metadata changed: %#v", admission)
	}
	if version.Reason != "media_version_loading" || media.Reason != "new_version_required" || media.NodeID != "node-1" || media.TaskID != "task-1" {
		t.Fatal("media metadata changed")
	}
}

func TestToolSnapshotConflictSharedIdentity(t *testing.T) {
	err := cloudAgentSnapshotConflictError("画布已变化")
	var app *kernel.AppError
	if !errors.As(err, &app) || app.Status != 409 || app.Code != 409 || app.Message != "画布已变化" {
		t.Fatalf("snapshot app error changed: %#v", err)
	}
	if !errors.Is(err, ErrCloudAgentSnapshotConflict) || !cloudAgentSnapshotConflict(fmt.Errorf("outer: %w", err)) {
		t.Fatal("snapshot conflict identity changed")
	}
	if cloudAgentSnapshotConflict(errors.New("canvas snapshot conflict")) {
		t.Fatal("text match acquired snapshot identity")
	}
}
