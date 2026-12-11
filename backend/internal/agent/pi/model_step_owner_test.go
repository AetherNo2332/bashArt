package pi

import (
	"errors"
	"testing"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

func TestAckModelStepAdmission(t *testing.T) {
	taskErr := errors.New("task read failed")
	cleared := false
	noop := func() error { cleared = true; return nil }
	tests := []struct {
		name    string
		facts   ModelStepAckFacts
		task    ModelStepTaskState
		readErr error
		wantErr bool
		want    bool
	}{
		{name: "terminal run", facts: ModelStepAckFacts{RunStatus: "completed", ActiveTaskID: "task-1", TaskID: "task-1"}},
		{name: "already acknowledged", facts: ModelStepAckFacts{RunStatus: "running", TaskID: "task-1"}},
		{name: "foreign task", facts: ModelStepAckFacts{RunStatus: "running", ActiveTaskID: "task-2", TaskID: "task-1"}, wantErr: true},
		{name: "task read error", facts: ModelStepAckFacts{RunStatus: "running", ActiveTaskID: "task-1", TaskID: "task-1"}, readErr: taskErr, wantErr: true},
		{name: "live task", facts: ModelStepAckFacts{RunStatus: "running", ActiveTaskID: "task-1", TaskID: "task-1"}, task: ModelStepTaskState{Status: string(model.TaskStatusRunning)}, wantErr: true},
		{name: "terminal task", facts: ModelStepAckFacts{RunStatus: "running", ActiveTaskID: "task-1", TaskID: "task-1"}, task: ModelStepTaskState{Status: string(model.TaskStatusSucceeded)}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cleared = false
			err := AckModelStep(test.facts, ModelStepAckPorts{
				Task: func(string) (ModelStepTaskState, error) {
					return test.task, test.readErr
				},
				Clear: noop,
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, test.wantErr)
			}
			if test.readErr != nil && !errors.Is(err, taskErr) {
				t.Fatalf("err = %v, want task read error", err)
			}
			if cleared != test.want {
				t.Fatalf("cleared = %v, want %v", cleared, test.want)
			}
		})
	}
}

func TestResolveModelStepViewAdmission(t *testing.T) {
	base := ModelStepViewFacts{ActiveTaskID: "task-1", LastStepTaskID: "task-1", CallLimits: agentruntime.CallLimits{ToolCallsPerStep: 1}, MaxOutputBytes: 32}
	timeout := "执行超过单步时限 " + agentruntime.StepTimeoutMessage
	tests := []struct {
		name      string
		facts     ModelStepViewFacts
		taskID    string
		task      ModelStepTaskView
		failText  string
		wantErr   bool
		wantFail  string
		wantState string
		wantDraft string
		wantError string
	}{
		{name: "foreign task", facts: base, taskID: "task-2", wantErr: true},
		{name: "timed out", facts: base, taskID: "task-1", task: ModelStepTaskView{ID: "task-1", Status: string(model.TaskStatusFailed), Error: timeout}, failText: "超时", wantFail: "timeout", wantState: "failed", wantError: "超时"},
		{name: "output violation", facts: base, taskID: "task-1", task: ModelStepTaskView{ID: "task-1", Status: string(model.TaskStatusSucceeded), ResultJSON: `{"toolCalls":[{"id":"a"},{"id":"b"}]}`}, wantFail: "run", wantState: "failed", wantError: agentruntime.OutputViolation("", 2, base.MaxOutputBytes, base.CallLimits)},
		{name: "running with draft", facts: ModelStepViewFacts{ActiveTaskID: "task-1", ActiveTextDraft: "draft"}, taskID: "task-1", task: ModelStepTaskView{ID: "task-1", Status: string(model.TaskStatusRunning)}, wantState: string(model.TaskStatusRunning), wantDraft: "draft"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			failed := ""
			view, err := ResolveModelStepView(test.facts, test.taskID, func(string) (ModelStepTaskView, error) {
				return test.task, nil
			}, ModelStepViewPorts{
				FailTimeout: func() error { failed = "timeout"; return nil },
				FailureText: func() (string, string) { return test.failText, "timeout" },
				FailRun:     func(string) error { failed = "run"; return nil },
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, test.wantErr)
			}
			if err != nil {
				return
			}
			if failed != test.wantFail {
				t.Fatalf("fail callback = %q, want %q", failed, test.wantFail)
			}
			if view.Status != test.wantState || view.TextDraft != test.wantDraft || view.Error != test.wantError {
				t.Fatalf("view = %+v, want status %q draft %q error %q", view, test.wantState, test.wantDraft, test.wantError)
			}
		})
	}
}
