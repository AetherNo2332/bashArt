package runtime

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/task/runtime"
)

// UserFailureMessage selects safe display text and reports whether the host
// must log the internal cause alongside the run's diagnostic identifier.
func UserFailureMessage(runID string, cause error) (message string, logCause bool) {
	if cause == nil {
		return "Agent 执行中断，请重新发送消息", false
	}
	var appErr *kernel.AppError
	if errors.As(cause, &appErr) && appErr != nil && ReadableMessage(appErr.Message) {
		return strings.TrimSpace(appErr.Message), false
	}
	if message := InnermostMessage(cause); ReadableMessage(message) {
		return message, false
	}
	return "Agent 执行中断，请重新发送消息；如反复出现，请把诊断号 " + runID + " 反馈给管理员", true
}

// InnermostMessage removes internal wrapping context from a failure.
func InnermostMessage(err error) string {
	for err != nil {
		next := errors.Unwrap(err)
		if next == nil {
			return strings.TrimSpace(err.Error())
		}
		err = next
	}
	return ""
}

// ReadableMessage accepts predominantly Chinese text without infrastructure,
// credential or stack details.
func ReadableMessage(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || !utf8.ValidString(message) || strings.ContainsAny(message, "\r\n\x00") {
		return false
	}
	han, letters := 0, 0
	for _, r := range message {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case r < unicode.MaxASCII && unicode.IsLetter(r):
			letters++
		}
	}
	if han == 0 || letters > han*2 {
		return false
	}
	return taskruntime.SafeTaskDiagnosticMessage(message) == kernel.TruncateRunes(message, 240) &&
		!taskmod.IsInfrastructureErrorText(message) && !taskmod.IsNetworkErrorText(message)
}
