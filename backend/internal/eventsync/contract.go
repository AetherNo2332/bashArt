package eventsync

import (
	"encoding/json"

	"yingce/backend/internal/eventbus"
	"yingce/backend/internal/eventbus/contract"
)

// Envelope / Cursor 与 eventbus/contract 完全同源：这里只做类型别名复用，
// 不定义同构新类型，避免前后端契约出现第二套形状。
type (
	Envelope = contract.Envelope
	Cursor   = contract.Cursor
)

// ErrReplayGap 与 eventbus 的回放缺口信号同源：cursor 超出可追溯窗口时，
// 调用方必须 reset，不能把部分回放当成追平。
var ErrReplayGap = eventbus.ErrReplayGap

// ScopeKey 是领域无关的隔离键。门面只认键本身，不认识任何业务实体类型。
type ScopeKey string

// ScopeKeyFor 用 eventbus 的作用域键编码构造隔离键：namespace/scope/subject/epoch
// 分别映射到 eventbus 的 User/Domain/ID/Epoch，字段对门面不透明。
func ScopeKeyFor(namespace, scope, subject, epoch string) ScopeKey {
	return ScopeKey(contract.Scope{
		User:   namespace,
		Domain: scope,
		ID:     subject,
		Epoch:  epoch,
	}.Key())
}

// ReadQuery 是一次只读取数的查询。Epoch 只在非空时与权威世代做等值比较。
type ReadQuery struct {
	Key   ScopeKey
	After Cursor
	Epoch string
	Limit int
}

// SnapshotQuery 请求冷启动/reset 基线；Payload 语义由注入方解释。
type SnapshotQuery struct {
	Key   ScopeKey
	Epoch string
}

// Watermark 是对齐判定所需的权威水位；字段由各域填充，门面不解释其业务含义。
type Watermark struct {
	ScopeKey string
	HeadSeq  int64
	// Revision 是服务端权威 revision（canvas 四要素之一）；域未提供时为 0，
	// 不参与排序比较，只用于对齐展示与等值归属。
	Revision    int64
	EarliestSeq int64
	// ClaimedSeq 是消费端自称的续传位点（ReadAfter 回填请求 cursor），
	// 不是服务端确认：Head 恒为 0，门面不据此推进任何确认水位。
	ClaimedSeq int64
	Epoch      string
	Gap        bool
}

// CatchUpState 是领域无关的追赶分类，取值与 canvas/commands 的既有枚举一致。
type CatchUpState string

const (
	// CatchUpContiguous 表示本页自请求游标无缝延续。
	CatchUpContiguous CatchUpState = "contiguous"
	// CatchUpEpochMismatch 表示确认世代与权威世代不一致，不续传。
	CatchUpEpochMismatch CatchUpState = "epochMismatch"
	// CatchUpMissingOrStale 表示记录缺失或超出可追溯窗口，只能 reset。
	CatchUpMissingOrStale CatchUpState = "missingOrStale"
	// CatchUpResetRequired 只保留枚举位；本门面不自行触发“变更过大”reset。
	CatchUpResetRequired CatchUpState = "resetRequired"
)

// Page 是一次 ReadAfter 的结果：事件页、续传游标与同一快照的权威水位。
// 零事件不等于已追平，消费端必须同时核对 Watermark.HeadSeq。
type Page struct {
	Events     []Envelope
	NextCursor Cursor
	Watermark  Watermark
	HasMore    bool
	CatchUp    CatchUpState
}

// Snapshot 是冷启动/reset 基线；Payload 是不透明领域状态，门面不解析。
type Snapshot struct {
	Key     ScopeKey
	Epoch   string
	HeadSeq int64
	Payload json.RawMessage
}
