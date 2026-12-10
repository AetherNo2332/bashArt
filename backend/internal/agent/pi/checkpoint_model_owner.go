package pi

import (
	"encoding/json"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type CheckpointModelFacts struct {
	ActiveTaskID, Role string
	Step               int
}
type CheckpointModelPorts struct {
	Read              func(string) (NativeTask, error)
	Disposition       func(string) string
	SettleVision      func(bool)
	RestoreEscalation func()
	StopEvent         func(CheckpointModelStop)
	Anchor            func()
	Acknowledge       func(string, string)
}
type CheckpointModelStop struct {
	Step                                                 int
	TaskID, Reason, Kind, Disposition                    string
	TerminalEventSeen, StopReasonPresent, StreamDoneSeen bool
	TextBytes, ReasoningBytes, CallCount                 int
}

func ApplyModelCheckpoint(input MessageCheckpoint, f CheckpointModelFacts, p CheckpointModelPorts) (bool, error) {
	if p.Read == nil || p.Disposition == nil || p.SettleVision == nil || p.RestoreEscalation == nil || p.StopEvent == nil || p.Anchor == nil || p.Acknowledge == nil {
		return false, ErrOwnerUnavailable
	}
	if f.Role != "assistant" || f.ActiveTaskID != input.TaskID {
		return false, kernel.Forbidden("Pi 模型任务与消息不匹配")
	}
	task, err := p.Read(input.TaskID)
	if err != nil {
		return false, err
	}
	if task.Status != "succeeded" {
		return false, kernel.BadAuthRequest("模型任务尚未成功")
	}
	var output struct {
		Text              string            `json:"text"`
		Reasoning         string            `json:"reasoning"`
		ToolCalls         []json.RawMessage `json:"toolCalls"`
		LegacyCalls       []json.RawMessage `json:"tool_calls"`
		StopReasonKind    string            `json:"stopReasonKind"`
		StopReason        string            `json:"stopReason"`
		TerminalEventSeen bool              `json:"terminalEventSeen"`
		StopReasonPresent bool              `json:"stopReasonPresent"`
		StreamDoneSeen    bool              `json:"streamDoneSeen"`
	}
	if json.Unmarshal(task.Result, &output) != nil {
		return false, kernel.BadAuthRequest("Pi 模型任务结果无效")
	}
	stop := strings.TrimSpace(output.StopReasonKind)
	if stop == "" {
		stop = agentruntime.NormalizeCloudAgentStopReason(output.StopReason)
	}
	disposition := p.Disposition(stop)
	p.SettleVision(disposition == agentruntime.CloudAgentStepDispositionAccept)
	publish := (len(output.ToolCalls) > 0 || len(output.LegacyCalls) > 0) && disposition == agentruntime.CloudAgentStepDispositionAccept
	if disposition != agentruntime.CloudAgentStepDispositionRetry {
		p.RestoreEscalation()
	}
	if publish {
		p.StopEvent(CheckpointModelStop{Step: f.Step, TaskID: input.TaskID, Reason: output.StopReason, Kind: stop, Disposition: disposition, TerminalEventSeen: output.TerminalEventSeen, StopReasonPresent: output.StopReasonPresent, StreamDoneSeen: output.StreamDoneSeen, TextBytes: len(output.Text), ReasoningBytes: len(output.Reasoning), CallCount: max(len(output.ToolCalls), len(output.LegacyCalls))})
	}
	p.Anchor()
	p.Acknowledge(input.TaskID, CheckpointAssistantEntryID(input))
	return publish, nil
}
