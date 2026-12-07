package store

import (
	"encoding/json"
	"strings"
	"testing"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
)

func TestTaskStateMapsEveryPersistedStatus(t *testing.T) {
	cases := map[model.TaskStatus]cp.TaskState{
		model.TaskStatusQueued:              cp.TaskStateQueued,
		model.TaskStatusRunning:             cp.TaskStateRunning,
		model.TaskStatusSucceeded:           cp.TaskStateSucceeded,
		model.TaskStatusFailed:              cp.TaskStateFailed,
		model.TaskStatusCancelled:           cp.TaskStateCancelled,
		model.TaskStatusSubmissionUncertain: cp.TaskStateUncertain,
		model.TaskStatus("future_status"):   cp.TaskStateUnknown,
	}
	for status, want := range cases {
		if got := TaskState(status); got != want {
			t.Errorf("TaskState(%q) = %q, want %q", status, got, want)
		}
	}
}

func TestBillingOrderStateKeepsUnknownForReview(t *testing.T) {
	if got := BillingOrderState(""); got != cp.BillingOrderUnknown {
		t.Fatalf("empty status = %q, want no order", got)
	}
	if got := BillingOrderState(model.BillingStatus("future_status")); got != cp.BillingOrderUncertain {
		t.Fatalf("unknown status = %q, want uncertain", got)
	}
}

func TestTaskFactsSanitizesUserVisibleError(t *testing.T) {
	facts := TaskFacts(model.Task{
		ID: "task-1", Status: model.TaskStatusFailed, Error: "upstream failed for task-secret-123",
	})
	if strings.Contains(facts.ErrorMessage, "task-secret-123") {
		t.Fatalf("error message leaked task id: %q", facts.ErrorMessage)
	}
	if facts.TaskID != "task-1" || facts.State != cp.TaskStateFailed {
		t.Fatalf("facts = %+v", facts)
	}
}

func TestResultExtractsStableResourcesWithoutUpstreamURLs(t *testing.T) {
	task := model.Task{ResultJSON: `{"text":"done","images":[{"resourceId":"res-1","mimeType":"image/png","bytes":12,"width":3,"height":4,"url":"https://upstream.example/private"}]}`}
	result := Result(task)
	if result == nil || result.Text != "done" || len(result.Resources) != 1 {
		t.Fatalf("result = %+v", result)
	}
	resource := result.Resources[0]
	if resource.ResourceID != "res-1" || resource.Kind != "image" || resource.Bytes != 12 || resource.Width != 3 || resource.Height != 4 {
		t.Fatalf("resource = %+v", resource)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "upstream.example") {
		t.Fatal("result must not expose upstream URLs")
	}
	if Result(model.Task{ResultJSON: "not-json"}) != nil {
		t.Fatal("invalid result json must not project resources")
	}
}
