package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/kernel"
)

func TestUserFailureMessagePreservesSafeCauseAndHostLoggingDecision(t *testing.T) {
	for _, test := range []struct {
		cause    error
		want     string
		logCause bool
	}{
		{nil, "Agent 执行中断，请重新发送消息", false},
		{kernel.BadAuthRequest("  视频时长不受支持  "), "视频时长不受支持", false},
		{fmt.Errorf("load session: %w", errors.New("画布已变化，请重新读取")), "画布已变化，请重新读取", false},
		{errors.New("dial tcp private.invalid:443"), "Agent 执行中断，请重新发送消息；如反复出现，请把诊断号 run-safe 反馈给管理员", true},
	} {
		got, logCause := UserFailureMessage("run-safe", test.cause)
		if got != test.want || logCause != test.logCause {
			t.Fatalf("cause %v produced %q, log=%v; want %q, log=%v", test.cause, got, logCause, test.want, test.logCause)
		}
	}
	for _, message := range []string{
		"访问失败 https://private.invalid?token=secret",
		"凭据错误 token=secret",
		"网络失败 dial tcp private.invalid",
		"内部错误\n第二行",
		"English internal error",
		string([]byte{0xff}),
	} {
		if ReadableMessage(message) {
			t.Fatalf("internal diagnostic accepted for display: %q", message)
		}
	}
	if got := InnermostMessage(nil); got != "" {
		t.Fatalf("nil cause produced text: %q", got)
	}
	if !ReadableMessage(strings.Repeat("长", 241)) {
		t.Fatal("readable message length policy changed")
	}
}
