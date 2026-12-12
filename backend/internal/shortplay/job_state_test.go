package shortplay

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestTaskOutcomeMapsTerminalStates(t *testing.T) {
	cases := []struct {
		status model.TaskStatus
		want   string
	}{
		{model.TaskStatusSucceeded, JobSucceeded},
		{model.TaskStatusFailed, JobFailed},
		{model.TaskStatusCancelled, JobFailed},
		{model.TaskStatusSubmissionUncertain, JobFailed},
	}
	for _, item := range cases {
		run, terminal := TaskOutcome(item.status)
		if !terminal || run.Status != item.want {
			t.Fatalf("status %s => %+v terminal=%v", item.status, run, terminal)
		}
	}
	if _, terminal := TaskOutcome(model.TaskStatusRunning); terminal {
		t.Fatal("running must stay non-terminal")
	}
}

func TestAssetMediaStatusForOutcome(t *testing.T) {
	if status := AssetMediaStatusForOutcome(model.TaskStatusSucceeded); status != ImageReady {
		t.Fatalf("success status = %s", status)
	}
	for _, status := range []model.TaskStatus{model.TaskStatusFailed, model.TaskStatusCancelled, model.TaskStatusSubmissionUncertain} {
		if got := AssetMediaStatusForOutcome(status); got != ImageFailed {
			t.Fatalf("%s status = %s", status, got)
		}
	}
	if got := AssetMediaStatusForOutcome(model.TaskStatusRunning); got != "" {
		t.Fatalf("running media status = %s", got)
	}
}

func TestJobTaskTypeAndTerminalStatus(t *testing.T) {
	cases := map[string]string{
		JobExtract:     "canvas_text",
		JobAssetImage:  "canvas_image",
		JobAssetAudio:  "canvas_audio",
		JobAssetSync:   "",
		"unknown-kind": "",
	}
	for kind, want := range cases {
		if got := JobTaskType(kind); got != want {
			t.Fatalf("JobTaskType(%q) = %q, want %q", kind, got, want)
		}
	}
	for _, status := range []string{JobSucceeded, JobFailed, JobCanceled} {
		if !TerminalJobStatus(status) {
			t.Fatalf("%s must be terminal", status)
		}
	}
	for _, status := range []string{JobQueued, JobRunning, ""} {
		if TerminalJobStatus(status) {
			t.Fatalf("%s must not be terminal", status)
		}
	}
}
