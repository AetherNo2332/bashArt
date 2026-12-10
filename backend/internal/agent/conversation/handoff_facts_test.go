package conversation

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestContinuationReplyPrefersFinalAssistantText(t *testing.T) {
	messages := []ContinuationMessage{
		{Text: "先看画布"},
		{Text: "本轮完成", Final: true},
		{Text: "过程补充"},
	}
	if got := ContinuationReply("任务结果", messages); got != "本轮完成" {
		t.Fatalf("ContinuationReply() = %q，期望 final 正文", got)
	}
	if got := ContinuationReply("任务结果", nil); got != "任务结果" {
		t.Fatalf("无 assistant 正文时应回退任务结果，got %q", got)
	}
	if got := ContinuationReply("任务结果", []ContinuationMessage{{Text: "过程正文"}}); got != "过程正文" {
		t.Fatalf("无 final 时应取最后一条正文，got %q", got)
	}
	if got := ContinuationReply("", nil); got != "" {
		t.Fatalf("没有可用正文时应返回空，got %q", got)
	}
}

func TestBuildHandoffFrameOmitsQuietCompletedTurn(t *testing.T) {
	if _, emit := BuildHandoffFrame(HandoffFacts{ParentRunID: "run-1", Status: "completed"}); emit {
		t.Fatal("安静完成的轮次不应产出交接帧")
	}
	// 空白任务 ID 不是已提交事实，不能把安静完成撑成交接帧。
	if _, emit := BuildHandoffFrame(HandoffFacts{ParentRunID: "run-1", Status: "completed", SubmittedTaskIDs: []string{"  ", ""}}); emit {
		t.Fatal("空白任务 ID 不应产出交接帧")
	}
	// 非 completed 状态即使没有事件也保留事实帧。
	frame, emit := BuildHandoffFrame(HandoffFacts{ParentRunID: "run-1", Status: "running"})
	if !emit || frame.Status != "running" || frame.Kind != HandoffKind || frame.Source != "server" || frame.Authority == "" {
		t.Fatalf("running 轮次必须留下交接事实：%+v emit=%v", frame, emit)
	}
	if frame.SubmittedTaskIDs != nil || frame.FailureReason != "" {
		t.Fatalf("无事实时不应伪造字段：%+v", frame)
	}
}

func TestBuildHandoffFrameFailureFallback(t *testing.T) {
	frame, emit := BuildHandoffFrame(HandoffFacts{
		ParentRunID:        "parent-run",
		Status:             "failed",
		FailureMessage:     "上游返回 401：https://api.example.test/v1?key=secret",
		FailureMessageSafe: false,
	})
	if !emit || frame.FailureReason != handoffUnsafeReason {
		t.Fatalf("未脱敏失败文案必须回退固定说法：%+v", frame)
	}
	frame, _ = BuildHandoffFrame(HandoffFacts{
		ParentRunID: "parent-run", Status: "failed",
		FailureMessage: "模型服务响应超时，请稍后重试", FailureMessageSafe: true,
	})
	if frame.FailureReason != "模型服务响应超时，请稍后重试" {
		t.Fatalf("安全失败文案应原样保留：%q", frame.FailureReason)
	}
	// 空失败文案沿用状态兜底，仍走同一安全判定。
	frame, _ = BuildHandoffFrame(HandoffFacts{
		ParentRunID: "parent-run", Status: "failed",
		FailureMessage: "  ", FailureMessageSafe: true,
	})
	if frame.FailureReason != "failed" {
		t.Fatalf("空失败文案应回退状态：%q", frame.FailureReason)
	}
	if got := HandoffFailureText("failed", "  模型超时  "); got != "模型超时" {
		t.Fatalf("HandoffFailureText() = %q", got)
	}
	if got := HandoffFailureText(" failed ", " "); got != "failed" {
		t.Fatalf("状态兜底应 trim，got %q", got)
	}
}

func TestBuildHandoffFrameTruncatesFailureReason(t *testing.T) {
	long := strings.Repeat("原因", 200)
	frame, emit := BuildHandoffFrame(HandoffFacts{
		ParentRunID: "parent-run", Status: "failed",
		FailureMessage: long, FailureMessageSafe: true,
	})
	if !emit {
		t.Fatal("失败轮次必须产出帧")
	}
	runes := []rune(frame.FailureReason)
	if len(runes) != handoffFailureReasonRunes+3 || !strings.HasSuffix(frame.FailureReason, "...") {
		t.Fatalf("失败文案截断不符合 240+... 边界：%d", len(runes))
	}
}

func TestBuildHandoffFrameNormalizesSubmittedTaskIDs(t *testing.T) {
	facts := HandoffFacts{
		ParentRunID: "parent-run", Status: "completed",
		SubmittedTaskIDs: []string{
			" task-1 ", "task-2", "", "task-1",
			"task-3", "task-4", "task-5", "task-6", "task-7", "task-8", "task-9", "task-10",
		},
	}
	frame, emit := BuildHandoffFrame(facts)
	if !emit {
		t.Fatal("有已提交任务时不得省略交接帧")
	}
	want := []string{"task-1", "task-2", "task-3", "task-4", "task-5", "task-6", "task-7", "task-8"}
	if len(frame.SubmittedTaskIDs) != len(want) {
		t.Fatalf("SubmittedTaskIDs = %#v", frame.SubmittedTaskIDs)
	}
	for index, id := range want {
		if frame.SubmittedTaskIDs[index] != id {
			t.Fatalf("SubmittedTaskIDs[%d] = %q，期望 %q", index, frame.SubmittedTaskIDs[index], id)
		}
	}
	// 帧必须持有独立切片，后续改动入参不能影响已组装事实。
	facts.SubmittedTaskIDs[0] = "mutated"
	if frame.SubmittedTaskIDs[0] != "task-1" {
		t.Fatal("帧复用了调用方切片")
	}
}

func TestBuildHandoffFrameCarriesCanvasChangesAndUnknownStatus(t *testing.T) {
	changes := []HandoffChange{{Operation: "canvas_apply_ops", NodeIDs: []string{"n1"}, ActionCount: 1}}
	frame, emit := BuildHandoffFrame(HandoffFacts{
		ParentRunID: "parent-run", CanvasChanges: changes, OmittedCanvasChanges: 3,
	})
	if !emit || frame.Status != handoffUnknownStatus {
		t.Fatalf("空状态应兜底 unknown：%+v emit=%v", frame, emit)
	}
	if frame.Kind != HandoffKind || frame.Source != "server" || frame.ParentRunID != "parent-run" {
		t.Fatalf("帧身份字段错误：%+v", frame)
	}
	if len(frame.CanvasChanges) != 1 || frame.CanvasChanges[0].NodeIDs[0] != "n1" || frame.OmittedCanvasChanges != 3 {
		t.Fatalf("画布变更事实丢失：%+v", frame)
	}
}

func TestUnreadableHandoffFrameIsFailSafe(t *testing.T) {
	frame := UnreadableHandoffFrame("parent-run")
	if frame.Source != "server" || frame.Kind != HandoffKind || frame.ParentRunID != "parent-run" || frame.Status != "failed" {
		t.Fatalf("兜底帧身份字段错误：%+v", frame)
	}
	if frame.FailureReason != handoffUnreadableReason || frame.Authority != handoffUnreadableAuthority {
		t.Fatalf("兜底帧文案错误：%+v", frame)
	}
	if frame.SubmittedTaskIDs != nil || frame.CanvasChanges != nil {
		t.Fatalf("解析失败时不得携带事件事实：%+v", frame)
	}
	var decoded HandoffFrame
	if err := json.Unmarshal([]byte(EncodeHandoffFrame(frame)), &decoded); err != nil || decoded.Status != "failed" {
		t.Fatalf("兜底帧必须可解码：%v %+v", err, decoded)
	}
}

func TestEncodeHandoffFrameDropsChangesIntoByteBudget(t *testing.T) {
	frame := HandoffFrame{
		Source: "server", Kind: HandoffKind, ParentRunID: "parent-run",
		Status: "completed", Authority: handoffAuthority,
	}
	for index := 0; index < 100; index++ {
		frame.CanvasChanges = append(frame.CanvasChanges, HandoffChange{
			Operation:   "canvas_apply_ops",
			NodeIDs:     []string{"node-1"},
			NodeTitles:  []string{strings.Repeat("标题", 300)},
			ActionCount: 1,
		})
	}
	encoded := EncodeHandoffFrame(frame)
	if len(encoded) > HandoffFrameBytes {
		t.Fatalf("交接帧 %d 字节超出上限 %d", len(encoded), HandoffFrameBytes)
	}
	var decoded HandoffFrame
	if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.CanvasChanges) == 0 || len(decoded.CanvasChanges) >= 100 {
		t.Fatalf("应保留部分改动并裁掉其余：%d", len(decoded.CanvasChanges))
	}
	if len(decoded.CanvasChanges)+decoded.OmittedCanvasChanges != 100 {
		t.Fatalf("改动计数不自洽：kept=%d omitted=%d", len(decoded.CanvasChanges), decoded.OmittedCanvasChanges)
	}
}

func TestEncodeHandoffFrameTruncatesFailureReasonAsLastResort(t *testing.T) {
	frame := HandoffFrame{
		Source: "server", Kind: HandoffKind, ParentRunID: "parent-run",
		Status: "failed", FailureReason: strings.Repeat("故", 5000), Authority: handoffAuthority,
	}
	encoded := EncodeHandoffFrame(frame)
	if len(encoded) > HandoffFrameBytes {
		t.Fatalf("交接帧 %d 字节超出上限 %d", len(encoded), HandoffFrameBytes)
	}
	var decoded HandoffFrame
	if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
		t.Fatal(err)
	}
	if runes := len([]rune(decoded.FailureReason)); runes != 120+3 {
		t.Fatalf("失败文案未按 120+... 兜底：%d", runes)
	}
}

func TestIsDeliveredInterjection(t *testing.T) {
	events := []DeliveredInterjection{{MessageID: "m1", Text: "补充一句"}}
	committed := []string{"m1"}
	if !IsDeliveredInterjection("user", "", "【用户插话】补充一句", events, committed) {
		t.Fatal("已提交的插话应按正文匹配为已交付")
	}
	if !IsDeliveredInterjection("user", "user_interjection", "任意正文", nil, nil) {
		t.Fatal("插话来源应直接视为已交付")
	}
	cases := []struct {
		role, source, content string
		events                []DeliveredInterjection
		committed             []string
	}{
		{"assistant", "", "【用户插话】补充一句", events, committed},
		{"user", "", "普通文本", events, committed},
		{"user", "", "【用户插话】补充一句", events, nil},
		{"user", "", "【用户插话】补充一句", []DeliveredInterjection{{MessageID: "", Text: ""}}, committed},
		{"user", "", "【用户插话】被改写", events, committed},
	}
	for _, tc := range cases {
		if IsDeliveredInterjection(tc.role, tc.source, tc.content, tc.events, tc.committed) {
			t.Fatalf("不应判定为已交付：%+v", tc)
		}
	}
}
