package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

// 各协议的原始终止原因必须收敛成同一套内部词表；认不出来的一律 unknown。
func TestNormalizeCloudAgentStopReason(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "OpenAI 正常结束", raw: "stop", want: CloudAgentStopKindStop},
		{name: "Claude 正常结束", raw: "end_turn", want: CloudAgentStopKindStop},
		{name: "停止序列", raw: "stop_sequence", want: CloudAgentStopKindStop},
		{name: "Responses 完成", raw: "completed", want: CloudAgentStopKindStop},
		{name: "OpenAI 请求工具", raw: "tool_calls", want: CloudAgentStopKindToolCalls},
		{name: "OpenAI 旧版函数调用", raw: "function_call", want: CloudAgentStopKindToolCalls},
		{name: "Claude 请求工具", raw: "tool_use", want: CloudAgentStopKindToolCalls},
		{name: "OpenAI 输出截断", raw: "length", want: CloudAgentStopKindLength},
		{name: "Claude 输出截断", raw: "max_tokens", want: CloudAgentStopKindLength},
		{name: "Responses 输出到顶", raw: "max_output_tokens", want: CloudAgentStopKindLength},
		{name: "输入撞上下文窗口", raw: "model_context_window_exceeded", want: CloudAgentStopKindContextLimit},
		{name: "服务端工具挂起", raw: "pause_turn", want: CloudAgentStopKindPause},
		{name: "拒答", raw: "refusal", want: CloudAgentStopKindRefusal},
		{name: "内容过滤", raw: "content_filter", want: CloudAgentStopKindContentFilter},
		{name: "未完成但没给原因", raw: "incomplete", want: CloudAgentStopKindIncompleteUnknown},
		{name: "大小写与空格", raw: "  MAX_TOKENS ", want: CloudAgentStopKindLength},
		{name: "缺字段", raw: "", want: CloudAgentStopKindUnknown},
		{name: "只有空白", raw: "   ", want: CloudAgentStopKindUnknown},
		{name: "未识别取值", raw: "something_new", want: CloudAgentStopKindUnknown},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if got := NormalizeCloudAgentStopReason(item.raw); got != item.want {
				t.Fatalf("normalize(%q) = %q, want %q", item.raw, got, item.want)
			}
		})
	}
}

// ResolveStopReason 是结果契约的 typed 入口：原文只 trim、大小写保留，kind 必须归一。
func TestResolveStopReason(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantRaw string
		want    string
	}{
		{name: "保留原文大小写", raw: "  MAX_TOKENS ", wantRaw: "MAX_TOKENS", want: CloudAgentStopKindLength},
		{name: "正常结束", raw: "stop", wantRaw: "stop", want: CloudAgentStopKindStop},
		{name: "空原文", raw: "", wantRaw: "", want: CloudAgentStopKindUnknown},
		{name: "未知取值不等于正常结束", raw: "something_new", wantRaw: "something_new", want: CloudAgentStopKindUnknown},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			got := ResolveStopReason(item.raw)
			if got.Raw != item.wantRaw || got.Kind != item.want {
				t.Fatalf("ResolveStopReason(%q) = %+v, want raw=%q kind=%q", item.raw, got, item.wantRaw, item.want)
			}
		})
	}
}

// Responses 协议只有 status=incomplete 时才需要看 incomplete_details.reason；
// failed/cancelled 等非完成态原样返回，交给归一化落到 unknown。
func TestCloudAgentResponsesStopReason(t *testing.T) {
	cases := []struct {
		name     string
		facts    ResponsesStopFacts
		wantRaw  string
		wantKind string
	}{
		{name: "完成", facts: ResponsesStopFacts{Status: "completed"}, wantRaw: "completed", wantKind: CloudAgentStopKindStop},
		{name: "完成的大小写与空格", facts: ResponsesStopFacts{Status: " COMPLETED "}, wantRaw: "completed", wantKind: CloudAgentStopKindStop},
		{name: "输出到顶", facts: ResponsesStopFacts{Status: "incomplete", IncompleteReason: "max_output_tokens"}, wantRaw: "max_output_tokens", wantKind: CloudAgentStopKindLength},
		{name: "内容过滤", facts: ResponsesStopFacts{Status: "incomplete", IncompleteReason: "content_filter"}, wantRaw: "content_filter", wantKind: CloudAgentStopKindContentFilter},
		{name: "reason trim 后识别", facts: ResponsesStopFacts{Status: "INCOMPLETE", IncompleteReason: " max_tokens "}, wantRaw: "max_tokens", wantKind: CloudAgentStopKindLength},
		{name: "没有 reason 的 incomplete", facts: ResponsesStopFacts{Status: "incomplete"}, wantRaw: "incomplete", wantKind: CloudAgentStopKindIncompleteUnknown},
		{name: "只有空白的 reason", facts: ResponsesStopFacts{Status: "incomplete", IncompleteReason: "   "}, wantRaw: "incomplete", wantKind: CloudAgentStopKindIncompleteUnknown},
		{name: "失败不是完成", facts: ResponsesStopFacts{Status: "failed"}, wantRaw: "failed", wantKind: CloudAgentStopKindUnknown},
		{name: "cancelled 不是完成", facts: ResponsesStopFacts{Status: "cancelled"}, wantRaw: "cancelled", wantKind: CloudAgentStopKindUnknown},
		{name: "canceled 不是完成", facts: ResponsesStopFacts{Status: "canceled"}, wantRaw: "canceled", wantKind: CloudAgentStopKindUnknown},
		{name: "queued 不是完成", facts: ResponsesStopFacts{Status: "queued"}, wantRaw: "queued", wantKind: CloudAgentStopKindUnknown},
		{name: "in_progress 不是完成", facts: ResponsesStopFacts{Status: "in_progress"}, wantRaw: "in_progress", wantKind: CloudAgentStopKindUnknown},
		{name: "未识别状态", facts: ResponsesStopFacts{Status: "new_state"}, wantRaw: "new_state", wantKind: CloudAgentStopKindUnknown},
		{name: "没有状态", facts: ResponsesStopFacts{}, wantRaw: "", wantKind: CloudAgentStopKindUnknown},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			raw := CloudAgentResponsesStopReason(item.facts)
			if raw != item.wantRaw {
				t.Fatalf("ResponsesStopReason(%+v) = %q, want %q", item.facts, raw, item.wantRaw)
			}
			if kind := NormalizeCloudAgentStopReason(raw); kind != item.wantKind {
				t.Fatalf("normalize(%q) = %q, want %q", raw, kind, item.wantKind)
			}
		})
	}
}

func TestCloudAgentResponsesStatusFailed(t *testing.T) {
	cases := []struct {
		status string
		want   bool
	}{
		{status: "failed", want: true},
		{status: "cancelled", want: true},
		{status: "canceled", want: true},
		{status: " FAILED ", want: true},
		{status: "completed", want: false},
		{status: "incomplete", want: false},
		{status: "queued", want: false},
		{status: "in_progress", want: false},
		{status: "", want: false},
	}
	for _, item := range cases {
		if got := CloudAgentResponsesStatusFailed(item.status); got != item.want {
			t.Fatalf("ResponsesStatusFailed(%q) = %v, want %v", item.status, got, item.want)
		}
	}
}

// 事件载荷的字段必须与既有 wire 契约逐键一致；截断/部分答复标记从 kind 派生。
func TestCloudAgentStopReasonPayloadMapsTypedFacts(t *testing.T) {
	facts := StepStopFacts{TerminalEventSeen: true, StopReasonPresent: true, StreamDoneSeen: true}
	got := CloudAgentStopReasonPayload(StopReasonPayloadInput{
		Step:           4,
		TaskID:         "task-1",
		Reason:         StopReason{Raw: "length", Kind: CloudAgentStopKindLength},
		Disposition:    CloudAgentStepDispositionRetry,
		Facts:          facts,
		TextBytes:      11,
		ReasoningBytes: 7,
		ToolCalls:      2,
	})
	want := StopReasonPayload{
		Step:              4,
		TaskID:            "task-1",
		StopReason:        "length",
		StopReasonKind:    CloudAgentStopKindLength,
		TerminalEventSeen: true,
		StopReasonPresent: true,
		StreamDoneSeen:    true,
		Truncated:         true,
		PartialAnswer:     false,
		Disposition:       CloudAgentStepDispositionRetry,
		TextBytes:         11,
		ReasoningBytes:    7,
		ToolCalls:         2,
	}
	if got != want {
		t.Fatalf("payload = %+v, want %+v", got, want)
	}

	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if len(decoded) != 13 {
		t.Fatalf("payload keys = %d, want 13: %s", len(decoded), encoded)
	}
	for key, value := range map[string]any{
		"step":              float64(4),
		"taskId":            "task-1",
		"stopReason":        "length",
		"stopReasonKind":    CloudAgentStopKindLength,
		"terminalEventSeen": true,
		"stopReasonPresent": true,
		"streamDoneSeen":    true,
		"truncated":         true,
		"partialAnswer":     false,
		"disposition":       CloudAgentStepDispositionRetry,
		"textBytes":         float64(11),
		"reasoningBytes":    float64(7),
		"toolCalls":         float64(2),
	} {
		if decoded[key] != value {
			t.Fatalf("payload[%q] = %v, want %v", key, decoded[key], value)
		}
	}
}

// 截断/部分答复标记不是布尔入参，必须从归一化 kind 派生，避免事件与处置口径漂移。
func TestCloudAgentStopReasonPayloadDerivesFlagsFromKind(t *testing.T) {
	cases := []struct {
		name            string
		kind            string
		wantTruncated   bool
		wantPartial     bool
		wantDisposition string
	}{
		{name: "截断重试", kind: CloudAgentStopKindLength, wantTruncated: true, wantDisposition: CloudAgentStepDispositionRetry},
		{name: "上下文窗口是部分答复", kind: CloudAgentStopKindContextLimit, wantPartial: true, wantDisposition: CloudAgentStepDispositionAccept},
		{name: "正常结束", kind: CloudAgentStopKindStop, wantDisposition: CloudAgentStepDispositionAccept},
		{name: "未知按可用处理", kind: CloudAgentStopKindUnknown, wantDisposition: CloudAgentStepDispositionAccept},
		{name: "挂起失败", kind: CloudAgentStopKindPause, wantDisposition: CloudAgentStepDispositionFail},
		{name: "内容过滤失败", kind: CloudAgentStopKindContentFilter, wantDisposition: CloudAgentStepDispositionFail},
		{name: "未完成且无原因失败", kind: CloudAgentStopKindIncompleteUnknown, wantDisposition: CloudAgentStepDispositionFail},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			state := &StopRetryState{}
			payload := CloudAgentStopReasonPayload(StopReasonPayloadInput{
				Reason:      StopReason{Raw: item.kind, Kind: item.kind},
				Disposition: CloudAgentStepStopDisposition(state, item.kind),
			})
			if payload.Truncated != item.wantTruncated || payload.PartialAnswer != item.wantPartial {
				t.Fatalf("flags = truncated:%v partial:%v, want truncated:%v partial:%v",
					payload.Truncated, payload.PartialAnswer, item.wantTruncated, item.wantPartial)
			}
			if payload.Disposition != item.wantDisposition {
				t.Fatalf("disposition = %q, want %q", payload.Disposition, item.wantDisposition)
			}
		})
	}
}

// 处置按 kind 显式分支：只有 length 有重试额度，其余失败不靠重发变好。
func TestCloudAgentStepStopDispositionBoundaries(t *testing.T) {
	cases := []struct {
		name  string
		state *StopRetryState
		kind  string
		want  string
	}{
		{name: "正常结束", kind: CloudAgentStopKindStop, want: CloudAgentStepDispositionAccept},
		{name: "请求工具", kind: CloudAgentStopKindToolCalls, want: CloudAgentStepDispositionAccept},
		{name: "上下文窗口到顶按部分答复发布", kind: CloudAgentStopKindContextLimit, want: CloudAgentStepDispositionAccept},
		{name: "拿不到原因暂按可用处理", kind: CloudAgentStopKindUnknown, want: CloudAgentStepDispositionAccept},
		{name: "length 无状态时失败关闭", state: nil, kind: CloudAgentStopKindLength, want: CloudAgentStepDispositionFail},
		{name: "首次截断重试", state: &StopRetryState{}, kind: CloudAgentStopKindLength, want: CloudAgentStepDispositionRetry},
		{name: "截断额度用尽", state: &StopRetryState{TruncatedStepEscalated: CloudAgentMaxTruncatedStepEscalations}, kind: CloudAgentStopKindLength, want: CloudAgentStepDispositionFail},
		{name: "截断额度超限", state: &StopRetryState{TruncatedStepEscalated: CloudAgentMaxTruncatedStepEscalations + 1}, kind: CloudAgentStopKindLength, want: CloudAgentStepDispositionFail},
		{name: "服务端工具挂起不发布", kind: CloudAgentStopKindPause, want: CloudAgentStepDispositionFail},
		{name: "内容过滤不发布", kind: CloudAgentStopKindContentFilter, want: CloudAgentStepDispositionFail},
		{name: "拒答不发布", kind: CloudAgentStopKindRefusal, want: CloudAgentStepDispositionFail},
		{name: "未完成但无原因不发布", kind: CloudAgentStopKindIncompleteUnknown, want: CloudAgentStepDispositionFail},
		{name: "空 kind 不默认接受", kind: "", want: CloudAgentStepDispositionFail},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if got := CloudAgentStepStopDisposition(item.state, item.kind); got != item.want {
				t.Fatalf("disposition(%q) = %q, want %q", item.kind, got, item.want)
			}
		})
	}
}

// 升级快照必须保留"升级前"的开关值（用指针区分没保存与保存的 false），且只保存第一次。
func TestCloudAgentEscalateTruncatedStepPreservesOriginalSwitches(t *testing.T) {
	state := &StopRetryState{ForceThinkingOff: true, BoostStepOutputBudget: false}
	CloudAgentEscalateTruncatedStep(state)
	if state.TruncatedStepEscalated != 1 || !state.ForceThinkingOff || !state.BoostStepOutputBudget {
		t.Fatalf("升级后状态 = %+v", state)
	}
	if state.EscalationRestore == nil || state.EscalationRestore.ForceThinkingOff == nil || state.EscalationRestore.BoostStepOutputBudget == nil {
		t.Fatalf("升级快照不完整: %+v", state.EscalationRestore)
	}
	if !*state.EscalationRestore.ForceThinkingOff || *state.EscalationRestore.BoostStepOutputBudget {
		t.Fatalf("升级快照不是升级前的值: %+v", state.EscalationRestore)
	}
	// 二次升级不得覆盖第一次保存的原始值。
	CloudAgentEscalateTruncatedStep(state)
	if state.TruncatedStepEscalated != 2 || !*state.EscalationRestore.ForceThinkingOff || *state.EscalationRestore.BoostStepOutputBudget {
		t.Fatalf("二次升级覆盖了快照: escalated=%d restore=%+v", state.TruncatedStepEscalated, state.EscalationRestore)
	}
	CloudAgentRestoreEscalationSwitches(state)
	if !state.ForceThinkingOff || state.BoostStepOutputBudget || state.EscalationRestore != nil {
		t.Fatalf("复位后状态 = %+v", state)
	}
}

func TestCloudAgentStepStopFailureReason(t *testing.T) {
	if got := CloudAgentStepStopFailureReason(CloudAgentStopKindLength); got != CloudAgentTruncatedStepReason {
		t.Fatalf("length failure reason = %q, want %q", got, CloudAgentTruncatedStepReason)
	}
	if got := CloudAgentStepStopFailureReason(CloudAgentStopKindPause); got != "step_stop_"+CloudAgentStopKindPause {
		t.Fatalf("pause failure reason = %q", got)
	}
}

func TestCloudAgentStopReasonLabelUnknown(t *testing.T) {
	if got := CloudAgentStopReasonLabel(CloudAgentStopKindUnknown, ""); !strings.Contains(got, "没有返回") {
		t.Fatalf("空原因 label = %q", got)
	}
	if got := CloudAgentStopReasonLabel(CloudAgentStopKindUnknown, "future_reason"); !strings.Contains(got, "future_reason") {
		t.Fatalf("未知原因 label = %q", got)
	}
	if got := CloudAgentStopReasonLabel(CloudAgentStopKindLength, "length"); !strings.Contains(got, "输出上限") {
		t.Fatalf("截断 label = %q", got)
	}
}
