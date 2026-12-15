package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Snapshot 是 Store.Snapshot 的返回值：一块画布的一致读。
// 它是行级中性形状——字符串路径 + json.RawMessage 值，不含节点语义。
type Snapshot struct {
	Canvas CanvasRecord
	// Nodes 含已软删的节点行（Deleted=true），由调用方决定如何用。
	Nodes []NodeRecord
	// Fields 是字段行；已软删节点的字段行保留（软删只打节点标记，不物理清理）。
	Fields []FieldRecord
}

// CanvasRecord 是画布行。
type CanvasRecord struct {
	ID string
	// OwnerScope 是归属范围，由 Authorizer 判定用（canvas 不自己比对 owner）。
	OwnerScope string
	// Revision 是画布级单调版本，写事务推进它。
	Revision int64
}

// NodeRecord 是节点身份行。节点类型不可变，版本随字段变更单调递增。
type NodeRecord struct {
	ID      string
	Type    string
	Version int64
	Deleted bool
}

// FieldRecord 是一条字段行——画布内容的唯一真源。
type FieldRecord struct {
	NodeID  string
	Path    string
	Value   json.RawMessage
	Version int64
}

// Tx 是一次写事务的全部输入。写核负责语义，Store 只负责原子应用。
type Tx struct {
	CanvasID string
	OpID     string
	Surface  Surface
	// BodyHash 是命令体规范化摘要，落命令日志用于幂等判定。
	BodyHash string
	// BaseRevision 是写核读快照时看到的画布 revision，Store 以它为 CAS 基线。
	BaseRevision int64
	// Nodes 是节点行的新建 / 版本推进 / 软删。
	Nodes []NodeWrite
	// Fields 是字段行的写入 / 删除。
	Fields []FieldMutation
	// Receipt 原样落命令日志：同 op_id 重放时读出来当原回执返回。
	Receipt Receipt
}

// NodeWrite 是一条节点行变更。新建时 Version=1；软删时 Deleted=true 且 Version 递增。
type NodeWrite struct {
	ID      string
	Type    string
	Version int64
	Deleted bool
}

// FieldMutation 是一条字段行变更。Unset=true 时删除该行，Value 忽略。
type FieldMutation struct {
	NodeID  string
	Path    string
	Unset   bool
	Value   json.RawMessage
	Version int64
}

// CommandRecord 是一条已记录命令，用于幂等判定与重放原回执。
type CommandRecord struct {
	Revision int64
	BodyHash string
	Receipt  Receipt
}

// 游标编解码：线格式不透明，只由服务端产生与解析。

const cursorPrefix = "rev:"

// ErrInvalidCursor 表示游标不可解析或已失效。调用方必须显式选择
// "从快照冷启动"或"报错"，不得静默从头重放。
var ErrInvalidCursor = errors.New("canvas: invalid cursor")

// NewCursor 由 revision 生成不透明游标。
func NewCursor(revision int64) Cursor {
	return Cursor(cursorPrefix + strconv.FormatInt(revision, 10))
}

// ParseCursor 解析游标为 revision。空游标表示"从最早开始"，返回 0。
func ParseCursor(c Cursor) (int64, error) {
	if c == "" {
		return 0, nil
	}
	s := string(c)
	if !strings.HasPrefix(s, cursorPrefix) {
		return 0, fmt.Errorf("%w: %q", ErrInvalidCursor, s)
	}
	rev, err := strconv.ParseInt(strings.TrimPrefix(s, cursorPrefix), 10, 64)
	if err != nil || rev < 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidCursor, s)
	}
	return rev, nil
}
