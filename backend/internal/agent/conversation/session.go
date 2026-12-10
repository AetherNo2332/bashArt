// Package conversation 是 Agent 会话族的纯规则层：会话名与消息校验、权限等级、
// 幂等标识、子会话状态签名、延迟消息队列与交接帧事实组装。
//
// 它不依赖 repository、app 或业务域包；会话目录、运行创建、事件/画布解码与
// 投递由调用方完成，这里只保证"同名会话、重复调用、子会话状态与交接事实"的
// 判据一致。
package conversation

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MessageMaxRunes 是单条会话消息上限。
	MessageMaxRunes = 4000
	// SummaryRunes 是会话提示摘要上限。
	SummaryRunes = 120
	// NameMaxRunes 是会话语义 name 上限。
	NameMaxRunes = 24
)

var (
	ErrNameEmpty        = errors.New("会话 name 不能为空")
	ErrNameBlank        = errors.New("会话 name 不能是纯空白")
	ErrMessageEmpty     = errors.New("消息内容不能为空")
	ErrMessageInvalid   = errors.New("消息内容包含无效字符")
	ErrPermissionMode   = errors.New("permissionMode 无效")
	ErrQueueInvalid     = errors.New("会话队列消息无效")
	ErrQueueDuplicate   = errors.New("会话队列消息重复")
	ErrQueueUnavailable = errors.New("会话队列不可用")
)

// PermissionRank 把权限模式映射为可比较的等级；未知模式返回 -1。
// 子会话只能继承同级或更低的权限，不能用空串或拼写绕过。
func PermissionRank(mode string) int {
	switch mode {
	case "request_approval":
		return 1
	case "auto":
		return 2
	}
	return -1
}

// CreateIdempotencyKey 是 conversation_create 的稳定幂等键。
func CreateIdempotencyKey(parentRunID, name string) string {
	return fmt.Sprintf("conv-create:%s:%s", parentRunID, name)
}

// MessageID 是 conversation_send 的稳定消息 ID。
func MessageID(senderRunID, callID string) string {
	return fmt.Sprintf("conv-send:%s:%s", senderRunID, callID)
}

// ValidateName 复刻本地 model 层会话名校验：只允许中英文、数字、-、_ 和空格。
func ValidateName(name string) error {
	if name == "" {
		return ErrNameEmpty
	}
	if strings.TrimSpace(name) == "" {
		return ErrNameBlank
	}
	if count := utf8.RuneCountInString(name); count > NameMaxRunes {
		return fmt.Errorf("会话 name 不能超过 %d 个字符，当前 %d 个", NameMaxRunes, count)
	}
	for _, r := range name {
		switch {
		case r == 0:
			return errors.New("会话 name 不能包含空字符")
		case unicode.IsControl(r):
			return errors.New("会话 name 不能包含控制字符")
		case r == ' ', r == '-', r == '_', unicode.IsLetter(r), unicode.IsDigit(r):
		default:
			return fmt.Errorf("会话 name 只允许中英文、数字、-、_ 和空格：%q 不合法", r)
		}
	}
	return nil
}

// MessageText 校验并裁剪会话消息正文。
func MessageText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", ErrMessageEmpty
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", ErrMessageInvalid
	}
	if utf8.RuneCountInString(text) > MessageMaxRunes {
		return "", fmt.Errorf("消息内容过长（上限 %d 字符）", MessageMaxRunes)
	}
	return text, nil
}

// ChildStatus 是父会话观察到的子会话状态。
type ChildStatus struct {
	Name   string
	Status string
	State  string
}

// TerminalStatus 与会话展示共用的终态集合；状态列值仍由持久化层拥有。
func TerminalStatus(status string) bool {
	switch status {
	case "completed", "failed", "cancelled", "rejected":
		return true
	default:
		return false
	}
}

// ChildState 把持久化状态映射成父会话展示状态。
func ChildState(status string) string {
	switch {
	case status == "":
		return "unknown"
	case status == "waiting_approval":
		return "waiting_approval"
	case TerminalStatus(status):
		return "done"
	default:
		return "running"
	}
}

// ChildStatusSignature 生成子会话状态签名与未终态数量。
func ChildStatusSignature(children []ChildStatus) (signature string, pending int) {
	parts := make([]string, 0, len(children))
	for _, child := range children {
		parts = append(parts, child.Status)
		if !TerminalStatus(child.Status) {
			pending++
		}
	}
	return strings.Join(parts, "|"), pending
}
