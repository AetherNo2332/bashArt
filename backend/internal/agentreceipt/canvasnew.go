package agentreceipt

// canvas new 回执投影：把 new 落点写入 output 的内部字段信封拆成
// writtenFields / defaultFields，正文与显式值不再回显给模型（避免重复计费）。
// 字段信封的解析与截断规则在 internal/agent/receipt；本文件只做 execute
// 具体类型到中性回执结构的适配。

import (
	"yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/canvascommand/execute"
)

// NewFieldMarker 标识 output 末尾的字段信封；模型回执里不会出现这行。
const NewFieldMarker = "@@canvas-new-fields@@"

// NewFieldReceiptRunes 是 Agent 视界单个默认字段值的截断长度。
const NewFieldReceiptRunes = 60

var canvasFieldEnvelope = receipt.FieldEnvelope{Marker: NewFieldMarker, MaxRunes: NewFieldReceiptRunes}

// NewReceiptProjector 只认 canvas 命令回执：把 new 的内部字段信封投影成
// writtenFields / defaultFields。没带信封的回执交回通用链路。
func NewReceiptProjector() Projector {
	return projectNewReceipt
}

func projectNewReceipt(toolName string, value any) (any, bool) {
	if toolName != "canvas" {
		return nil, false
	}
	switch typed := value.(type) {
	case execute.Receipt:
		out := NewReceiptMap(map[string]any{}, typed.Output)
		out["steps"] = projectNewStepValue(typed.Steps)
		if typed.Summary != "" {
			out["summary"] = typed.Summary
		}
		if typed.Error != "" {
			out["error"] = typed.Error
		}
		return out, true
	case *execute.Receipt:
		if typed == nil {
			return nil, false
		}
		return projectNewReceipt(toolName, *typed)
	case map[string]any:
		output, _ := typed["output"].(string)
		steps := typed["steps"]
		if !NewReceiptHasEnvelope(output) && !NewReceiptHasEnvelope(steps) {
			return nil, false
		}
		out := make(map[string]any, len(typed)+2)
		for key, item := range typed {
			if key != "output" && key != "steps" {
				out[key] = item
			}
		}
		out = NewReceiptMap(out, output)
		if _, exists := typed["steps"]; exists {
			out["steps"] = projectNewStepValue(steps)
		}
		return out, true
	default:
		return nil, false
	}
}

// NewReceiptMap 把一条 output 拆成「首行 + writtenFields + defaultFields」。
func NewReceiptMap(out map[string]any, output string) map[string]any {
	projected := receipt.ProjectFields(output, canvasFieldEnvelope)
	out["output"] = projected.Output
	if len(projected.Written) > 0 {
		out["writtenFields"] = projected.Written
	}
	if len(projected.Defaults) > 0 {
		out["defaultFields"] = projected.Defaults
	}
	return out
}

// NewReceiptFields 剥掉输出里的内部信封，返回面向模型的首行与两份清单。
func NewReceiptFields(output string) (string, []string, []string) {
	projected := receipt.ProjectFields(output, canvasFieldEnvelope)
	return projected.Output, projected.Written, projected.Defaults
}

// NewReceiptHasEnvelope 递归报告值里是否带 new 字段信封。
func NewReceiptHasEnvelope(value any) bool {
	switch typed := value.(type) {
	case execute.Receipt:
		return NewReceiptHasEnvelope(typed.Output) || NewReceiptHasEnvelope(typed.Steps)
	case []execute.OpResult:
		for _, item := range typed {
			if NewReceiptHasEnvelope(item.Output) {
				return true
			}
		}
	}
	return receipt.HasEnvelope(value, NewFieldMarker)
}

// projectNewStepValue 递归投影 program 批量回执：steps 里可能是结构体、
// map 或嵌套 result，不能只裁顶层。
func projectNewStepValue(value any) any {
	switch typed := value.(type) {
	case execute.OpResult:
		entry := map[string]any{"name": typed.Name, "status": typed.Status}
		if !NewReceiptHasEnvelope(typed.Output) {
			entry["command"] = typed.Source
		}
		entry = NewReceiptMap(entry, typed.Output)
		if typed.Error != "" {
			entry["error"] = typed.Error
		}
		return entry
	case []execute.OpResult:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = projectNewStepValue(item)
		}
		return out
	case map[string]any:
		hasEnvelope := NewReceiptHasEnvelope(typed["output"]) || NewReceiptHasEnvelope(typed["result"])
		out := make(map[string]any, len(typed)+2)
		for key, item := range typed {
			if hasEnvelope && (key == "command" || key == "source") {
				continue
			}
			switch key {
			case "output":
				out = NewReceiptMap(out, stringValue(item))
			case "result":
				out[key] = projectNewStepValue(item)
			default:
				out[key] = item
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = projectNewStepValue(item)
		}
		return out
	default:
		return value
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
