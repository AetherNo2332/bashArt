package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// CanvasSummary 是画布目录条目：画布行元数据与当前未软删节点数。
type CanvasSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	NodeCount int    `json:"nodeCount"`
	// CreatedAt / UpdatedAt 是 UTC RFC3339Nano 文本，由生命周期入口写入，存储层原样保留。
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// CanvasCreated 是创建画布的返回：新画布 id 与初始 revision（恒为 0）。
type CanvasCreated struct {
	CanvasID string `json:"canvasId"`
	Revision int64  `json:"revision"`
}

// CanvasSnapshot 是 Store.Snapshot 的返回值：一块画布的一致读。
// 它是行级中性形状——字符串路径 + json.RawMessage 值，不含节点语义。
// seam: canvas/store / Store.Snapshot 一致读返回值，内部形状
type CanvasSnapshot struct {
	Canvas CanvasRecord
	// Nodes 含已软删的节点行（Deleted=true），由调用方决定如何用。
	Nodes []NodeRecord
	// Fields 是字段行；已软删节点的字段行保留（软删只打节点标记，不物理清理）。
	Fields []FieldRecord
}

// CanvasRecord 是画布行。
// seam: canvas/store / 画布行（OwnerScope/Revision），内部形状
type CanvasRecord struct {
	ID string
	// OwnerScope 是归属范围，由 Authorizer 判定用（canvas 不自己比对 owner）。
	OwnerScope string
	// Revision 是画布级单调版本，写事务推进它。
	Revision int64
}

// NodeRecord 是节点身份行。节点类型不可变，版本随字段变更单调递增。
// seam: canvas/store / 节点身份行，内部形状
type NodeRecord struct {
	ID      string
	Type    string
	Version int64
	Deleted bool
}

// FieldRecord 是一条字段行——画布内容的唯一真源。
// seam: canvas/store / 字段行（画布内容唯一真源），内部形状
type FieldRecord struct {
	NodeID  string
	Path    string
	Value   json.RawMessage
	Version int64
}

// Tx 是一次写事务的全部输入。写核负责语义，Store 只负责原子应用。
// seam: canvas/write / 一次写事务输入，Store 原子应用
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
// seam: canvas/write / 节点行变更，内部形状
type NodeWrite struct {
	ID      string
	Type    string
	Version int64
	Deleted bool
}

// FieldMutation 是一条字段行变更。Unset=true 时删除该行，Value 忽略。
// seam: canvas/write / 字段行变更（unset 删行），内部形状
type FieldMutation struct {
	NodeID  string
	Path    string
	Unset   bool
	Value   json.RawMessage
	Version int64
}

// CommandRecord 是一条已记录命令，用于幂等判定与重放原回执。
// seam: canvas/store / 已记录命令（幂等/重放回执），内部形状
type CommandRecord struct {
	Revision int64
	BodyHash string
	Receipt  Receipt
}

// ---- 提交视图与运行态回写（canvas 域自有值类型；画布语义不出域） ----

// SubmissionView 是提交视图：某个可生成节点的只读提交快照。
// Snapshot 是泛化出域合同（foundation/submission，唯一真源）；其余字段是画布本地值，
// 供 HTTP 面 / 装配映射到 task 的通用 Intent 字段，不进入 task 的冻结快照。
type SubmissionView struct {
	CanvasID       string             `json:"canvasId"`
	NodeID         string             `json:"nodeId"`
	NodeType       string             `json:"nodeType"`
	Capability     string             `json:"capability"`
	Model          string             `json:"model"`
	Prompt         string             `json:"prompt"`
	Options        map[string]any     `json:"options,omitempty"`
	PointerVersion int64              `json:"pointerVersion"`
	BusinessRef    string             `json:"businessRef"`
	Snapshot       SubmissionSnapshot `json:"snapshot"`
}

// TaskResult 是 task 终态的 canvas 本地投影（纯值）：装配层的 task 结果 sink
// 把外部 Completion 映射成它，再交给 Writeback.ApplyResult。
type TaskResult struct {
	TaskID      string         `json:"taskId"`
	BusinessRef string         `json:"businessRef"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	At          string         `json:"at,omitempty"`
	Resources   []TaskResource `json:"resources,omitempty"`
}

// TaskResult 状态取值（与泛化任务终态对齐，但不依赖 task 包常量）。
const (
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"
	TaskStatusCanceled  = "canceled"
)

// TaskResource 是任务终态产出的一条资源事实（泛化：id + kind + role + name）。
type TaskResource struct {
	ID   string `json:"id"`
	Kind string `json:"kind,omitempty"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// businessRefPrefix 是 BusinessRef 的版本前缀。BusinessRef 对 task 是不透明路由串：
// task 只存与回传，不解析；格式只由 canvas 的 Encode/DecodeBusinessRef 维护。
const businessRefPrefix = "cvs1."

// EncodeBusinessRef 把（画布, 目标节点, 提交时 currentOutputId 字段行版本）编成不透明路由串。
// pointerVersion 是提交时冻结的 CAS 基线：回写时指针已被别人改过就只追加、不改指向。
func EncodeBusinessRef(canvasID, nodeID string, pointerVersion int64) string {
	return businessRefPrefix + canvasID + "." + nodeID + "." + strconv.FormatInt(pointerVersion, 10)
}

// DecodeBusinessRef 还原 EncodeBusinessRef 的三个分量。
func DecodeBusinessRef(ref string) (canvasID, nodeID string, pointerVersion int64, err error) {
	s := strings.TrimSpace(ref)
	if !strings.HasPrefix(s, businessRefPrefix) {
		return "", "", 0, fmt.Errorf("%w: business ref prefix", ErrInvalidCommand)
	}
	parts := strings.Split(strings.TrimPrefix(s, businessRefPrefix), ".")
	if len(parts) != 3 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", 0, fmt.Errorf("%w: business ref shape", ErrInvalidCommand)
	}
	rev, perr := strconv.ParseInt(parts[2], 10, 64)
	if perr != nil || rev < 0 {
		return "", "", 0, fmt.Errorf("%w: business ref version", ErrInvalidCommand)
	}
	return parts[0], parts[1], rev, nil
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
