package runops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/execute"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/canvascommand/plan"
)

// ProgramCall 是解释层输出的一条操作，沿用 canvas 工具名与参数形状。
type ProgramCall struct {
	Call      canvasruntime.Call
	Step      canvasruntime.CanvasShellStep
	Write     bool
	Connector canvasruntime.CanvasShellConnector
	Display   string
	Intent    string
}

// Program 是一条命令编译后的执行计划。
type Program struct {
	Ops    []ProgramCall
	Source string
}

// OpOutcome 是单个 op 的未脱敏执行结果。
type OpOutcome struct {
	Op         ProgramCall
	Result     any
	Err        error
	Skipped    bool
	SkipReason string
}

// Compile 是解释层的唯一入口：一条 canvas 调用 → op 列表。
// 它只编译，不判权限——那是执行层的事；编译本身转调门面，不再持有第二套词法。
func Compile(compiler facade.Facade, call canvasruntime.Call) (*Program, error) {
	if missing(compiler) {
		return nil, ErrUnavailable
	}
	if call.Function.Name != "canvas" {
		return nil, canvasruntime.CanvasShellError("invalid_arguments", fmt.Sprintf(
			"命令解释只适用于 canvas 工具；%q 没有命令面", call.Function.Name))
	}
	compiled, err := compiler.Compile(context.Background(), ToFacadeCall(call))
	if err != nil {
		return nil, err
	}
	return PlanToProgram(compiled, call), nil
}

// PlanToProgram 只做类型形状转换，供 prewarm 的旧符号继续消费。
func PlanToProgram(p *plan.Plan, call canvasruntime.Call) *Program {
	program := &Program{Ops: make([]ProgramCall, 0, len(p.Ops)), Source: p.Source}
	for _, op := range p.Ops {
		opCall := call
		opCall.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": op.Source})
		connector := canvasruntime.ConnectorFromString(op.Connector)
		program.Ops = append(program.Ops, ProgramCall{
			Call: opCall,
			Step: canvasruntime.CanvasCommandStep{
				Name: op.Name, Args: append([]string{}, op.Args...),
				Source: op.Source, Connector: connector,
			},
			Write:     op.Effect != canvascommand.EffectNone && op.Effect != canvascommand.EffectFilter,
			Connector: connector,
		})
	}
	return program
}

// WriteOps 取写操作；权限判据与执行层共用，避免各自遍历解析结果。
func WriteOps(ops []ProgramCall) []ProgramCall {
	writes := make([]ProgramCall, 0, len(ops))
	for _, op := range ops {
		if op.Write {
			writes = append(writes, op)
		}
	}
	return writes
}

// ShouldRun 按连接符与前一步成败决定是否执行本步。
func ShouldRun(connector canvasruntime.CanvasShellConnector, previousFailed bool) bool {
	switch connector {
	case canvasruntime.CanvasShellAnd:
		return !previousFailed
	case canvasruntime.CanvasShellOr:
		return previousFailed
	default:
		return true
	}
}

// ProgramReceipt 把逐步结果汇成一条工具回执：steps 逐条带状态，
// output 拼接各步骤文本，失败如实写明，不回滚已提交的写。
func ProgramReceipt(results []OpOutcome) (any, error) {
	steps := make([]any, 0, len(results))
	var output strings.Builder
	for _, item := range results {
		step := map[string]any{"command": strings.TrimSpace(item.Op.Step.Source)}
		switch {
		case item.Skipped:
			step["status"] = "skipped"
			if item.SkipReason != "" {
				step["reason"] = item.SkipReason
			}
		case item.Err != nil:
			step["status"] = "error"
			step["error"] = canvasruntime.CloudAgentSafeToolError(item.Err)
		default:
			step["status"] = "ok"
			step["output"] = OpText(item.Result)
			if text := OpText(item.Result); text != "" {
				output.WriteString(text)
				output.WriteString("\n")
			}
		}
		steps = append(steps, step)
	}
	var firstErr error
	for _, item := range results {
		if item.Err != nil {
			firstErr = item.Err
			break
		}
	}
	receipt := map[string]any{
		"output":  strings.TrimSuffix(output.String(), "\n"),
		"steps":   steps,
		"summary": fmt.Sprintf("已执行 %d 步画布程序", len(results)),
	}
	if firstErr != nil {
		receipt["error"] = canvasruntime.CloudAgentSafeToolError(firstErr)
	}
	return receipt, firstErr
}

// OpText 从 op 结果里取可展示文本。
func OpText(result any) string {
	switch typed := result.(type) {
	case string:
		return typed
	case map[string]any:
		if text, ok := typed["output"].(string); ok {
			return text
		}
		if text, ok := typed["text"].(string); ok {
			return text
		}
	}
	return ""
}

// NoProgress 报告整条程序没有任何一步产生输出。
func NoProgress(results []OpOutcome) bool {
	for _, item := range results {
		if !item.Skipped && item.Err == nil && OpText(item.Result) != "" {
			return false
		}
	}
	return true
}

// AllReads 报告整条程序是否全为只读。
func AllReads(results []OpOutcome) bool {
	for _, item := range results {
		if item.Op.Write {
			return false
		}
	}
	return true
}

// JoinReadOutputs 拼接所有只读步骤的输出。
func JoinReadOutputs(results []OpOutcome) string {
	var out strings.Builder
	for _, item := range results {
		if !item.Skipped && item.Err == nil {
			out.WriteString(OpText(item.Result))
			out.WriteString("\n")
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// FirstError 取第一条失败及其步号（1 起）。
func FirstError(results []OpOutcome) (error, int) {
	for index, item := range results {
		if item.Err != nil {
			return item.Err, index + 1
		}
	}
	return errors.New("程序执行失败"), 0
}

func ToFacadeCall(call canvasruntime.Call) canvascommand.Call {
	out := canvascommand.Call{
		ID:        call.ID,
		Tool:      call.Function.Name,
		Arguments: json.RawMessage(call.Function.Arguments),
	}
	if call.Function.Name == "canvas" {
		var args struct {
			Command string `json:"command"`
		}
		if agenttool.DecodeJSONObject(call.Function.Arguments, &args) == nil {
			out.Command = args.Command
		}
	}
	return out
}

func FromFacadeCall(call canvascommand.Call) canvasruntime.Call {
	var out canvasruntime.Call
	out.ID = call.ID
	out.Type = "function"
	out.Function.Name = call.Tool
	if out.Function.Name == "" {
		out.Function.Name = "canvas"
	}
	if len(call.Arguments) > 0 {
		out.Function.Arguments = string(call.Arguments)
	} else {
		out.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": call.Command})
	}
	return out
}

func FacadeReceipt(receipt execute.Receipt, program *Program) (json.RawMessage, []OpOutcome, error) {
	steps := make([]any, 0, len(receipt.Steps))
	outcomes := make([]OpOutcome, 0, len(receipt.Steps))
	for index, step := range receipt.Steps {
		entry := map[string]any{"command": strings.TrimSpace(step.Source), "status": step.Status}
		switch step.Status {
		case "skipped":
			if step.Error != "" {
				entry["reason"] = step.Error
			}
		case "error":
			entry["error"] = step.Error
		default:
			entry["output"] = step.Output
		}
		steps = append(steps, entry)
		outcome := OpOutcome{Skipped: step.Status == "skipped", SkipReason: step.Error}
		if program != nil && index < len(program.Ops) {
			outcome.Op = program.Ops[index]
		}
		if step.Error != "" && step.Status == "error" {
			outcome.Err = errors.New(step.Error)
		} else if step.Status != "skipped" {
			outcome.Result = step.Output
		}
		outcomes = append(outcomes, outcome)
	}
	result := map[string]any{"output": receipt.Output, "steps": steps, "summary": receipt.Summary}
	if len(receipt.CreatedNodeIDs) > 0 {
		result["createdNodeIds"] = append([]string{}, receipt.CreatedNodeIDs...)
	}
	if receipt.Error != "" {
		result["error"] = receipt.Error
	}
	raw, err := json.Marshal(result)
	return raw, outcomes, err
}
