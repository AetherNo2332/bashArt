package runops

import (
	"encoding/json"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/identity"
)

type CanvasReadSnapshot struct {
	CanvasID, OwnerID string
	Revision          int64
	Document          json.RawMessage
}
type CanvasCommandRead interface {
	Snapshot() (CanvasReadSnapshot, error)
	Open(CanvasReadSnapshot) error
	Execute(canvasruntime.CanvasCommandStep) (string, error)
	Delivered(string)
}
type CanvasReadStep struct {
	Command string `json:"command"`
	Output  string `json:"output"`
}
type CanvasCommandReadResult struct {
	CanvasID       string           `json:"canvasId"`
	Command        string           `json:"command"`
	Output         string           `json:"output"`
	Steps          []CanvasReadStep `json:"steps"`
	SnapshotHash   string           `json:"snapshotHash"`
	CanvasRevision int64            `json:"canvasRevision"`
}

func ReadCanvasCommand(op CanvasCommandRead, userID string, call canvasruntime.Call) (CanvasCommandReadResult, error) {
	var empty CanvasCommandReadResult
	if missing(op) {
		return empty, ErrUnavailable
	}
	var args struct {
		Command      string `json:"command"`
		SnapshotHash string `json:"snapshotHash"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return empty, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	steps, err := canvasruntime.CanvasCommandCompile(args.Command)
	if err != nil {
		return empty, err
	}
	for _, step := range steps {
		if step.Sensitive() {
			return empty, canvasruntime.CanvasCommandError("command", "invalid_value", fmt.Sprintf("%s 是写命令，不能走只读通道；这是服务端分派缺陷，请报告", step.Name))
		}
	}
	snapshot, err := op.Snapshot()
	if err != nil {
		return empty, err
	}
	if err = agentadapter.AuthorizeCanvas(identity.Principal{ID: userID}, agentadapter.CanvasRef{CanvasID: snapshot.CanvasID, OwnerID: snapshot.OwnerID}); err != nil {
		return empty, err
	}
	if err = op.Open(snapshot); err != nil {
		return empty, err
	}
	outputs := make([]CanvasReadStep, 0, len(steps))
	var combined strings.Builder
	for _, step := range steps {
		output, err := op.Execute(step)
		if err != nil {
			return empty, err
		}
		outputs = append(outputs, CanvasReadStep{Command: step.Name, Output: output})
		if combined.Len() > 0 {
			combined.WriteString("\n")
		}
		combined.WriteString(output)
	}
	text, _ := canvasruntime.CanvasCommandTruncate(combined.String(), 64<<10)
	op.Delivered(text)
	var doc map[string]any
	if err = json.Unmarshal(snapshot.Document, &doc); err != nil {
		return empty, err
	}
	return CanvasCommandReadResult{CanvasID: snapshot.CanvasID, Command: strings.TrimSpace(args.Command), Output: text, Steps: outputs, SnapshotHash: canvasruntime.CloudAgentCanvasHash(doc), CanvasRevision: snapshot.Revision}, nil
}
