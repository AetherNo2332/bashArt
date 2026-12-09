package app

// 画布 commandrun 程序执行层的兼容薄转发：编译与逐步执行都经 canvascommand 门面，
// 旧符号只为 prewarm 保留调用形状。执行原语仍是 4AI canvasCommand 引擎——
// 读走 canvasCommandHandleRead，写走 applyCloudAgentCanvasCommandWithLedger。
//
// 本文件是短播放 cloud_agent_canvas_run.go（程序执行层）的 4AI 适配，按用户裁决
// 改名为 commandrun：刻意不占用 4AI 的 cloud_agent_canvas_run.go（那是媒体批次引擎），
// 两者按名分治，杜绝同名异义的按名覆盖。
import (
	"context"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/platform"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/repository"
)

// cloudAgentCanvasCall 是解释层输出的一条操作，沿用 canvas 工具名与参数形状。
type cloudAgentCanvasCall struct {
	Call      cloudAgentCall
	Step      canvasruntime.CanvasShellStep
	Write     bool
	Connector canvasruntime.CanvasShellConnector
	Display   string
	Intent    string
}

// cloudAgentCanvasProgram 是一条命令编译后的执行计划。
type cloudAgentCanvasProgram struct {
	Ops    []cloudAgentCanvasCall
	Source string
}

// cloudAgentCanvasOpOutcome 是单个 op 的未脱敏执行结果。
type cloudAgentCanvasOpOutcome struct {
	Op         cloudAgentCanvasCall
	Result     any
	Err        error
	Skipped    bool
	SkipReason string
}

// cloudAgentCanvasCompile 是解释层的唯一入口：一条 canvas 调用 → op 列表。
// 它只编译，不判权限——那是执行层的事；编译本身转调门面，不再持有第二套词法。
func cloudAgentCanvasCompile(call cloudAgentCall) (*cloudAgentCanvasProgram, error) {
	if call.Function.Name != cloudAgentCanvasToolName {
		return nil, canvasruntime.CanvasShellError("invalid_arguments", fmt.Sprintf(
			"命令解释只适用于 canvas 工具；%q 没有命令面", call.Function.Name))
	}
	compiled, err := canvasCommandCompileFacade().Compile(context.Background(), toFacadeCall(call))
	if err != nil {
		return nil, err
	}
	return planToProgram(compiled, call), nil
}

// planToProgram 只做类型形状转换，供 prewarm 的旧符号继续消费。
func planToProgram(p *plan.Plan, call cloudAgentCall) *cloudAgentCanvasProgram {
	program := &cloudAgentCanvasProgram{Ops: make([]cloudAgentCanvasCall, 0, len(p.Ops)), Source: p.Source}
	for _, op := range p.Ops {
		opCall := call
		opCall.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": op.Source})
		connector := canvasruntime.ConnectorFromString(op.Connector)
		program.Ops = append(program.Ops, cloudAgentCanvasCall{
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

// cloudAgentCanvasWriteOps 取写操作；权限判据与执行层共用，避免各自遍历解析结果。
func cloudAgentCanvasWriteOps(ops []cloudAgentCanvasCall) []cloudAgentCanvasCall {
	writes := make([]cloudAgentCanvasCall, 0, len(ops))
	for _, op := range ops {
		if op.Write {
			writes = append(writes, op)
		}
	}
	return writes
}

// cloudAgentCanvasShouldRun 按连接符与前一步成败决定是否执行本步。
func cloudAgentCanvasShouldRun(connector canvasruntime.CanvasShellConnector, previousFailed bool) bool {
	switch connector {
	case canvasruntime.CanvasShellAnd:
		return !previousFailed
	case canvasruntime.CanvasShellOr:
		return previousFailed
	default:
		return true
	}
}

// cloudAgentCanvasCommandRunCompiledOutcomes 经门面执行计划，并额外返回未脱敏的逐步结果——
// 预执行要靠它定位「哪一步、什么错误」。它只保留旧符号形状，编排语义全在模块里。
func cloudAgentCanvasCommandRunCompiledOutcomes(repo *repository.Repository, userID, canvasID string, state *cloudAgentRuntime, call cloudAgentCall, program *cloudAgentCanvasProgram, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder, services ...*Service) (any, []cloudAgentCanvasOpOutcome, error) {
	if program == nil || len(program.Ops) == 0 {
		return nil, nil, canvasruntime.CanvasShellError("invalid_value", "命令没有编译出任何操作；这是服务端缺陷，请报告")
	}
	adapter := &canvasCommandAdapter{
		service: firstService(services...), state: state, call: call, repo: repo,
		userID: userID, canvasID: canvasID, policy: policy,
		recorder: recorder, services: services,
	}
	facadeService := facade.New(adapter.container())
	ctx := context.Background()
	fc := toFacadeCall(call)
	class, err := facadeService.Classify(ctx, fc)
	if err != nil {
		return nil, nil, err
	}
	if class != canvascommand.ClassRead {
		return nil, nil, canvasruntime.CanvasShellError("invalid_value", "写命令不能走预执行通道；预执行必须零副作用")
	}
	runtime := canvasCommandRuntimeFor(userID, state)
	receipt, _, err := facadeService.Execute(ctx, runtime, fc, nil)
	result, outcomes := receiptToApp(receipt, program)
	return result, outcomes, err
}

// cloudAgentCanvasProgramReceipt 把逐步结果汇成一条工具回执：steps 逐条带状态，
// output 拼接各步骤文本，失败如实写明，不回滚已提交的写。
func cloudAgentCanvasProgramReceipt(results []cloudAgentCanvasOpOutcome) (any, error) {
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
			step["output"] = cloudAgentCanvasOpText(item.Result)
			if text := cloudAgentCanvasOpText(item.Result); text != "" {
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

// cloudAgentCanvasOpText 从 op 结果里取可展示文本。
func cloudAgentCanvasOpText(result any) string {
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

// cloudAgentCanvasNoProgress 报告整条程序没有任何一步产生输出。
func cloudAgentCanvasNoProgress(results []cloudAgentCanvasOpOutcome) bool {
	for _, item := range results {
		if !item.Skipped && item.Err == nil && cloudAgentCanvasOpText(item.Result) != "" {
			return false
		}
	}
	return true
}

// cloudAgentCanvasAllReads 报告整条程序是否全为只读。
func cloudAgentCanvasAllReads(results []cloudAgentCanvasOpOutcome) bool {
	for _, item := range results {
		if item.Op.Write {
			return false
		}
	}
	return true
}

// cloudAgentCanvasJoinReadOutputs 拼接所有只读步骤的输出。
func cloudAgentCanvasJoinReadOutputs(results []cloudAgentCanvasOpOutcome) string {
	var out strings.Builder
	for _, item := range results {
		if !item.Skipped && item.Err == nil {
			out.WriteString(cloudAgentCanvasOpText(item.Result))
			out.WriteString("\n")
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// cloudAgentCanvasFirstError 取第一条失败及其步号（1 起）。
func cloudAgentCanvasFirstError(results []cloudAgentCanvasOpOutcome) (error, int) {
	for index, item := range results {
		if item.Err != nil {
			return item.Err, index + 1
		}
	}
	return errors.New("程序执行失败"), 0
}
