package eventsync

import "context"

// Log 是持久化事件链的只读门面，适配器由各域注入；门面不绑定 canvas。
// 这里刻意没有 Append/Ack：写入仍留在各域原有写核，ack 水位由消费端持久化
// cursor 并在下次 ReadAfter(after) 中隐式表达，服务端不引入新的 ack 表。
type Log interface {
	// ReadAfter 返回 After 之后的事件页及同一快照的权威水位；实现必须在
	// cursor 落后于可追溯下界时给出 gap 信号，不能返回半页假装追平。
	ReadAfter(ctx context.Context, q ReadQuery) (Page, error)
	// Head 只返回当前权威水位，不读取事件。
	Head(ctx context.Context, key ScopeKey) (Watermark, error)
	// Snapshot 返回冷启动/reset 基线；门面不解释 Payload 语义。
	Snapshot(ctx context.Context, q SnapshotQuery) (Snapshot, error)
}
