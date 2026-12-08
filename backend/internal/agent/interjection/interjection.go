package interjection

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// 单条插话的字符数上限。与 ask_user 的回答、审批理由同量级 —— 插话是"补一句话"，
// 不是第二条提示词；真需要长文应当走新一轮。
const MaxRunes = 4000

// IDMemory 是已送达/已丢弃插话 id 的有界记忆：只用于重试幂等，不随运行时长增长。
const IDMemory = 32

// 模型可见的来源标签。
const (
	SourceUser       = "user_interjection"
	SourcePermission = "permission_notice"
	SourceGeneration = "generation_notice"
)

var (
	ErrEmptyText   = errors.New("interjection text is empty")
	ErrInvalidText = errors.New("interjection text is invalid")
	ErrTextTooLong = errors.New("interjection text is too long")
	ErrInvalidID   = errors.New("interjection id is invalid")
)

// Item 是一条尚未送达的插话。
type Item struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
	// PermissionFrom 仅权限通知使用：通知生成时模型最后知道的权限。
	PermissionFrom string    `json:"permissionFrom,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

// ValidateText trims and validates one user interjection.
func ValidateText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", ErrEmptyText
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", ErrInvalidText
	}
	if utf8.RuneCountInString(text) > MaxRunes {
		return "", ErrTextTooLong
	}
	return text, nil
}

// ValidateID validates a client-provided idempotency key.
func ValidateID(messageID string) error {
	if messageID == "" || !utf8.ValidString(messageID) || utf8.RuneCountInString(messageID) > 160 {
		return ErrInvalidID
	}
	return nil
}

// Accepting reports whether a run still accepts interjections. Terminal states
// reject so the browser can keep the message for the next turn.
func Accepting(status string) bool {
	return status == "running" || status == "queued" || status == "waiting_approval"
}

// Seen is the idempotency check: queued, or already delivered/dropped.
func Seen(pending []Item, recent []string, messageID string) bool {
	if messageID == "" {
		return false
	}
	for _, item := range pending {
		if item.ID == messageID {
			return true
		}
	}
	for _, id := range recent {
		if id == messageID {
			return true
		}
	}
	return false
}

// Remember appends an id to the bounded recent list, dropping the oldest.
func Remember(recent []string, messageID string) []string {
	if messageID == "" {
		return recent
	}
	recent = append(recent, messageID)
	if len(recent) > IDMemory {
		recent = recent[len(recent)-IDMemory:]
	}
	return recent
}

// Content renders the model-visible text. Permission and generation notices are
// already authored messages; user text gets the explicit interjection prefix.
func Content(item Item, notice bool) string {
	if notice {
		return item.Text
	}
	return "【用户插话】" + item.Text
}

// Source maps an item source to the stable event/model label.
func Source(item Item, permissionSource, generationSource string) string {
	if item.Source == permissionSource {
		return SourcePermission
	}
	if item.Source == generationSource {
		return SourceGeneration
	}
	return SourceUser
}
