package app

import (
	"bytes"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// cloudAgentToolService 取本轮已注入的服务。预执行与主运行共用同一份注入，
// 因此这里没有第二套服务查找逻辑。
func cloudAgentToolService(services []*Service) *Service {
	if len(services) == 0 {
		return nil
	}
	return services[0]
}

type CloudAgentPrewarmProgram = canvasruntime.CloudAgentPrewarmProgram

type cloudAgentPrewarmProgramStatement = canvasruntime.CloudAgentPrewarmProgramStatement

const cloudAgentCanvasToolName = "canvas"

const cloudAgentPrewarmProgramMaxBytes = 64 << 10

const cloudAgentPrewarmProgramMaxSteps = 32

var cloudAgentPrewarmProgramStatements = canvasruntime.CloudAgentPrewarmProgramStatements

var cloudAgentPrewarmProgramLineOf = canvasruntime.CloudAgentPrewarmProgramLineOf

var cloudAgentPrewarmProgramValidateArgs = canvasruntime.CloudAgentPrewarmProgramValidateArgs

var canvasShellPrewarmHasPositional = canvasruntime.CanvasShellPrewarmHasPositional

var cloudAgentPrewarmProgramStatementKey = canvasruntime.CloudAgentPrewarmProgramStatementKey

var cloudAgentPrewarmProgramCommandAllowed = canvasruntime.CloudAgentPrewarmProgramCommandAllowed

var cloudAgentPrewarmProgramAppendCommand = canvasruntime.CloudAgentPrewarmProgramAppendCommand

var cloudAgentPrewarmProgramHasStatement = canvasruntime.CloudAgentPrewarmProgramHasStatement

var cloudAgentPrewarmProgramReadsNode = canvasruntime.CloudAgentPrewarmProgramReadsNode

var cloudAgentPrewarmProgramReadStatements = canvasruntime.CloudAgentPrewarmProgramReadStatements

var cloudAgentPrewarmProgramItem = canvasruntime.CloudAgentPrewarmProgramItem

func cloudAgentPrewarmProgramCompile(program string) (*cloudAgentCanvasProgram, error) {
	call := cloudAgentCall{ID: "prewarm"}
	call.Function.Name = cloudAgentCanvasToolName
	call.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": program})
	return cloudAgentCanvasCompile(call)
}

func validateCloudAgentPrewarmProgram(program string) error {
	return canvasruntime.ValidatePrewarmProgram(program, func(source string) ([]canvasruntime.PrewarmOp, error) {
		compiled, err := cloudAgentPrewarmProgramCompile(source)
		if err != nil {
			return nil, err
		}
		ops := make([]canvasruntime.PrewarmOp, len(compiled.Ops))
		for index, op := range compiled.Ops {
			ops[index] = canvasruntime.PrewarmOp{Step: op.Step, Write: op.Write}
		}
		return ops, nil
	})
}

func marshalJSONNoHTMLEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

var cloudAgentCanvasOpsStalenessTolerant = canvasruntime.CloudAgentCanvasOpsStalenessTolerant

var cloudAgentApplyOpsReadSetSpec = canvasruntime.CloudAgentApplyOpsReadSetSpec

var cloudAgentPrewarmRawReason = canvasruntime.CloudAgentPrewarmRawReason

var cloudAgentPrewarmProgramStatementSource = canvasruntime.CloudAgentPrewarmProgramStatementSource

var cloudAgentPrewarmFailureError = canvasruntime.CloudAgentPrewarmFailureError

var cloudAgentPrewarmSingleLine = canvasruntime.CloudAgentPrewarmSingleLine

var cloudAgentPrewarmProgramSerializationFailure = canvasruntime.CloudAgentPrewarmProgramSerializationFailure

func cloudAgentPrewarmOutcomes(outcomes []cloudAgentCanvasOpOutcome) []canvasruntime.PrewarmOutcome {
	result := make([]canvasruntime.PrewarmOutcome, len(outcomes))
	for i, o := range outcomes {
		result[i] = canvasruntime.PrewarmOutcome{Source: o.Op.Step.Source, Err: o.Err, Skipped: o.Skipped}
	}
	return result
}

func cloudAgentPrewarmProgramFailure(program string, outcomes []cloudAgentCanvasOpOutcome, err error) error {
	return canvasruntime.CloudAgentPrewarmProgramFailure(program, cloudAgentPrewarmOutcomes(outcomes), err)
}

func cloudAgentPrewarmOutcomeFailure(program string, outcomes []cloudAgentCanvasOpOutcome) error {
	return canvasruntime.CloudAgentPrewarmOutcomeFailure(program, cloudAgentPrewarmOutcomes(outcomes))
}

func cloudAgentPrewarmProgramBudgetFailure() error {
	return canvasruntime.CloudAgentPrewarmProgramBudgetFailure(cloudAgentPrewarmResultBudgetSize)
}
