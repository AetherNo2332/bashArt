package scheduler

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSchedulerContinuationPromptBudgetKeepsTaskIdentity(t *testing.T) {
	tasks := []ContinuationTask{
		{TaskID: "task-b", NodeID: "node-b", Mode: "image", Title: "第二个镜头", Status: "succeeded"},
		{TaskID: "task-a", NodeID: "node-a", Mode: "video", Title: "第一个镜头", Status: "failed"},
	}
	batch := ContinuationBatch{
		ID: "batch-1", ExpectedTasks: 2, TerminalTasks: 2,
		ResultsJSON: `{"task-a":{"status":"failed","error":"timeout"},"task-b":{"status":"succeeded","summary":"ok"}}`,
		Instruction: strings.Repeat("继续", 4000),
	}
	prompt := BuildPrompt(batch, tasks, 16000)
	if got := utf8.RuneCountInString(prompt); got > 16000 {
		t.Fatalf("prompt runes = %d", got)
	}
	for _, taskID := range []string{"task-a", "task-b"} {
		if !strings.Contains(prompt, taskID) {
			t.Fatalf("prompt lost task identity %q", taskID)
		}
	}
	if strings.Index(prompt, "task-a") > strings.Index(prompt, "task-b") {
		t.Fatal("tasks are not sorted by taskId")
	}
	if !strings.Contains(prompt, "不是用户新消息") || !strings.Contains(prompt, "不要自动重新提交付费生成") {
		t.Fatalf("prompt lost contract framing: %s", prompt)
	}
}

func TestSchedulerContinuationPromptDegradesWithoutDroppingTasks(t *testing.T) {
	tasks := []ContinuationTask{
		{TaskID: "task-1", NodeID: "node-1", Mode: "image", Title: strings.Repeat("标题", 100), Status: "succeeded"},
		{TaskID: "task-2", NodeID: "node-2", Mode: "video", Title: strings.Repeat("标题", 100), Status: "failed"},
	}
	batch := ContinuationBatch{ID: "batch-2", ExpectedTasks: 2, TerminalTasks: 2}
	for _, limit := range []int{1400, 900, 700} {
		prompt := BuildPrompt(batch, tasks, limit)
		if got := utf8.RuneCountInString(prompt); got > limit {
			t.Fatalf("limit %d: prompt runes = %d", limit, got)
		}
		for _, taskID := range []string{"task-1", "task-2"} {
			if !strings.Contains(prompt, taskID) {
				t.Fatalf("limit %d lost task identity %q: %s", limit, taskID, prompt)
			}
		}
	}
}

func TestSchedulerContinuationPromptEmptyTasks(t *testing.T) {
	prompt := BuildPrompt(ContinuationBatch{ID: "empty", Instruction: "报告即可"}, nil, 16000)
	if !strings.Contains(prompt, "任务数：0") || !strings.Contains(prompt, "报告即可") {
		t.Fatalf("empty prompt = %s", prompt)
	}
}
