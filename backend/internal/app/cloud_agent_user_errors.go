package app

import (
	"errors"
	"log"
	"strings"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// 任务错误的用户可读分类已下沉到 internal/task；这里只保留 cloud-agent
// 专用的失败文案选择，以及 app 内部仍在使用的薄壳。

const (
	taskErrorNetworkMessage     = taskmod.NetworkErrorMessage
	taskErrorUnavailableMessage = taskmod.UnavailableErrorMessage
)

// userFacingTaskError 是 task.UserFacingError 的 app 侧薄壳。
func userFacingTaskError(raw string) string {
	return taskmod.UserFacingError(raw)
}

// userFacingTaskFailure 给任务失败加上"哪一步失败"的前缀，例如"图片生成失败：网络异常。"
func userFacingTaskFailure(task *model.Task) string {
	if task == nil {
		return "任务失败：" + userFacingTaskError("")
	}
	reason := userFacingTaskError(task.Error)
	if task.Status == model.TaskStatusCancelled && strings.TrimSpace(task.Error) == "" {
		reason = "任务已取消"
	}
	return userFacingTaskKind(task) + "失败：" + reason
}

func userFacingTaskKind(task *model.Task) string {
	switch {
	case task.Operation == cloudAgentStepOperation || task.Operation == cloudAgentOperation || task.Operation == cloudAgentContextCompactionOperation:
		return "模型调用"
	case task.Type == "canvas_image" || strings.Contains(task.Type, "image"):
		return "图片生成"
	case task.Type == "canvas_video" || strings.HasPrefix(task.Type, "video_") || strings.Contains(task.Type, "video"):
		return "视频生成"
	case strings.Contains(task.Type, "audio"):
		return "音频生成"
	case task.Type == "canvas_text":
		return "文本生成"
	}
	return "任务"
}

// cloudAgentUserFailureMessage 决定 Agent 运行失败时展示给用户的文字。
// 已经是中文、可读的原因（业务错误、任务失败原因）原样展示；内部英文诊断只写日志，
// 用户看到的是可操作的中文提示和诊断号，不会看到 Go/Node 的原始报错。
func cloudAgentUserFailureMessage(runID string, cause error) string {
	if cause == nil {
		return "Agent 执行中断，请重新发送消息"
	}
	var appErr *AppError
	if errors.As(cause, &appErr) && appErr != nil && cloudAgentReadableMessage(appErr.Message) {
		return strings.TrimSpace(appErr.Message)
	}
	if message := cloudAgentInnermostMessage(cause); cloudAgentReadableMessage(message) {
		return message
	}
	log.Printf("[Agent] internal failure run=%s: %v", runID, cause)
	return "Agent 执行中断，请重新发送消息；如反复出现，请把诊断号 " + runID + " 反馈给管理员"
}

// cloudAgentInnermostMessage 沿包装链找到最内层的错误文字。包装前缀（"load session: "
// 之类）是给日志看的内部上下文，不展示给用户。
func cloudAgentInnermostMessage(err error) string {
	for err != nil {
		next := errors.Unwrap(err)
		if next == nil {
			return strings.TrimSpace(err.Error())
		}
		err = next
	}
	return ""
}

// cloudAgentReadableMessage 只放行"以中文为主、不含地址/堆栈/凭证"的文字。
func cloudAgentReadableMessage(message string) bool {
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
	return safeTaskDiagnosticMessage(message) == truncateRunes(message, 240) &&
		!taskmod.IsInfrastructureErrorText(message) && !taskmod.IsNetworkErrorText(message)
}

func sanitizeUserVisibleError(value string) string {
	return taskmod.SanitizeUserVisibleError(value)
}
