package runtime

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
)

type FinishContinuation struct {
	When        string `json:"when"`
	Instruction string `json:"instruction"`
}

func finishArgumentError(field, issue, message string) error {
	return NewFieldArgumentError(NewArgumentError(kernel.BadAuthRequest(message)), field, issue)
}
func FinishRunArguments(arguments string, maxOutputBytes int) (string, *FinishContinuation, error) {
	var args struct {
		Summary      string              `json:"summary"`
		Continuation *FinishContinuation `json:"continuation"`
	}
	if err := tool.DecodeJSONObject(arguments, &args); err != nil {
		return "", nil, JSONArgumentError(err)
	}
	summary := strings.TrimSpace(args.Summary)
	if summary == "" {
		return "", nil, finishArgumentError("summary", "required", "finish_run 的 summary 是本轮给用户的最终答复，不能为空")
	}
	if len(summary) > maxOutputBytes {
		return "", nil, finishArgumentError("summary", "too_long", "finish_run 的 summary 过长，请精简到 "+fmt.Sprint(maxOutputBytes)+" 字节以内")
	}
	if args.Continuation == nil {
		return summary, nil, nil
	}
	when, instruction := strings.TrimSpace(args.Continuation.When), strings.TrimSpace(args.Continuation.Instruction)
	if when != "all_generations_terminal" {
		return "", nil, finishArgumentError("continuation.when", "invalid_value", "continuation.when 首版只支持 all_generations_terminal")
	}
	if instruction == "" {
		return "", nil, finishArgumentError("continuation.instruction", "required", "continuation.instruction 是下一轮的明确工作指令，不能为空")
	}
	if utf8.RuneCountInString(instruction) > 16000 {
		return "", nil, finishArgumentError("continuation.instruction", "too_long", "continuation.instruction 过长，请精简到 16000 字以内")
	}
	return summary, &FinishContinuation{When: when, Instruction: instruction}, nil
}
