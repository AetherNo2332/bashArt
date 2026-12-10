package conversation

import "strings"

// QueuedMessage 是一条等待投递给目标会话的消息。
type QueuedMessage struct {
	ID                   string
	SenderRunID          string
	TargetConversationID string
	Text                 string
}

// Queue 是会话延迟消息的纯 FIFO：同一消息 ID 只允许入队一次，
// 排空按入队顺序返回，已排空的 ID 仍视为重复。
//
// 它不负责持久化或并发；调用方必须用同一把锁保护单个会话的 Queue，
// 持久化失败时不得排空。
type Queue struct {
	items []QueuedMessage
	seen  map[string]struct{}
}

// NewQueue 创建空队列。
func NewQueue() *Queue {
	return &Queue{seen: map[string]struct{}{}}
}

// Enqueue 校验并追加一条消息。任何字段为空都 fail closed；重复 ID 返回
// ErrQueueDuplicate 且不改变队列。
func (q *Queue) Enqueue(message QueuedMessage) error {
	if q == nil {
		return ErrQueueUnavailable
	}
	if strings.TrimSpace(message.ID) == "" || strings.TrimSpace(message.SenderRunID) == "" ||
		strings.TrimSpace(message.TargetConversationID) == "" || strings.TrimSpace(message.Text) == "" {
		return ErrQueueInvalid
	}
	if q.seen == nil {
		q.seen = map[string]struct{}{}
	}
	if _, duplicate := q.seen[message.ID]; duplicate {
		return ErrQueueDuplicate
	}
	q.seen[message.ID] = struct{}{}
	q.items = append(q.items, message)
	return nil
}

// Drain 按入队顺序返回全部待投递消息并清空队列。
func (q *Queue) Drain() []QueuedMessage {
	if q == nil || len(q.items) == 0 {
		return nil
	}
	items := q.items
	q.items = nil
	return items
}

// Len 返回待投递消息数。
func (q *Queue) Len() int {
	if q == nil {
		return 0
	}
	return len(q.items)
}
