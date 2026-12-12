package context

import (
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/kernel"
)

var ErrFrameUnavailable = errors.New("Agent task context unavailable")

type TaskObservation struct {
	Found                bool
	ProjectID, Operation string
	Diagnostic           json.RawMessage
}
type TaskObservationPort interface {
	ObserveTask(userID, taskID string) (TaskObservation, error)
}
type TaskFrameFacts struct {
	ObservedAt                       time.Time
	RunID, UserID, ScopeID, UserGoal string
	Plan                             json.RawMessage
	TaskIDs                          []string
}
type TaskFrame struct {
	Source         string            `json:"source"`
	ObservedAt     time.Time         `json:"observedAt"`
	RunID          string            `json:"runId"`
	UserGoal       string            `json:"userGoal"`
	Plan           json.RawMessage   `json:"plan,omitempty"`
	Tasks          []json.RawMessage `json:"tasks"`
	OlderTaskCount int               `json:"olderTaskCount,omitempty"`
	Authority      string            `json:"authority"`
}

func ObserveTaskFrame(port TaskObservationPort, facts TaskFrameFacts) (TaskFrame, error) {
	if missingContextPort(port) {
		return TaskFrame{}, ErrFrameUnavailable
	}
	plan := facts.Plan
	if string(plan) == "null" || string(plan) == "[]" {
		plan = nil
	}
	frame := TaskFrame{Source: "task_repository", ObservedAt: facts.ObservedAt, RunID: facts.RunID, UserGoal: facts.UserGoal, Plan: plan, Tasks: []json.RawMessage{}, OlderTaskCount: max(0, len(facts.TaskIDs)-32), Authority: "状态观察，不是执行或重复提交的授权"}
	for _, id := range facts.TaskIDs[frame.OlderTaskCount:] {
		observed, err := port.ObserveTask(facts.UserID, id)
		if err != nil {
			return TaskFrame{}, err
		}
		if !observed.Found {
			raw, _ := json.Marshal(struct {
				TaskID string `json:"taskId"`
				Status string `json:"taskStatus"`
			}{id, "unavailable"})
			frame.Tasks = append(frame.Tasks, raw)
			continue
		}
		if observed.ProjectID != facts.ScopeID {
			return TaskFrame{}, kernel.BadAuthRequest("运行关联任务不属于当前画布")
		}
		if observed.Operation == "cloud_agent" || observed.Operation == "cloud_agent_step" {
			continue
		}
		frame.Tasks = append(frame.Tasks, observed.Diagnostic)
	}
	return frame, nil
}
