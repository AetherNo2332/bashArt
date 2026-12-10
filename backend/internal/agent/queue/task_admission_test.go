package queue

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

type admissionLookup struct {
	task  *model.Task
	err   error
	calls int
}

func (p *admissionLookup) TaskForUser(userID, taskID string) (*model.Task, error) {
	p.calls++
	return p.task, p.err
}

func TestTaskForAdmissionRequiresOwnerTaskAndRun(t *testing.T) {
	for _, test := range []struct {
		name string
		task model.Task
	}{
		{"owner", model.Task{ID: "task", UserID: "other", AgentRunID: "run"}},
		{"task", model.Task{ID: "other", UserID: "owner", AgentRunID: "run"}},
		{"run", model.Task{ID: "task", UserID: "owner", AgentRunID: "other"}},
		{"empty run", model.Task{ID: "task", UserID: "owner"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			lookup := &admissionLookup{task: &test.task}
			if got := TaskForAdmission(lookup, "owner", TaskAdmission{ID: "task", AgentRunID: "run"}); got != nil {
				t.Fatalf("foreign or incomplete task replayed: %#v", got)
			}
		})
	}
	task := &model.Task{ID: "task", UserID: "owner", AgentRunID: "run"}
	lookup := &admissionLookup{task: task}
	if got := TaskForAdmission(lookup, "owner", TaskAdmission{ID: "task", AgentRunID: "run"}); got != task {
		t.Fatal("current admission did not return the original task")
	}
	lookup.err = errors.New("lookup unavailable")
	if got := TaskForAdmission(lookup, "owner", TaskAdmission{ID: "task", AgentRunID: "run"}); got != nil {
		t.Fatal("lookup failure replayed a task")
	}
}

func TestTaskForAdmissionFailsClosedBeforeLookup(t *testing.T) {
	lookup := &admissionLookup{}
	for _, admission := range []TaskAdmission{{}, {ID: "task"}, {AgentRunID: "run"}} {
		if TaskForAdmission(lookup, "owner", admission) != nil {
			t.Fatal("incomplete admission replayed a task")
		}
	}
	valid := TaskAdmission{ID: "task", AgentRunID: "run"}
	if TaskForAdmission(nil, "owner", valid) != nil || TaskForAdmission(lookup, "", valid) != nil {
		t.Fatal("missing dependency or owner replayed a task")
	}
	if lookup.calls != 0 {
		t.Fatalf("incomplete admission made %d lookups", lookup.calls)
	}
}
