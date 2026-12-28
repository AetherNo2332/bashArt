// Package api 是 canvas 域的对外契约：操作面、命令与回执形状、三个门面。
//
// 本包只有声明与纯值（接口 / DTO / 常量 / 错误分类），不含实现：
// 它不 import 本 module 的任何子包，子包与外部实现方都只 import 它。
// 外部能力一律以端口形式在 deps.go 声明，由装配层注入实现。
package api

import (
	"context"
	"encoding/json"

	"bashart/backend/foundation/identity"
	fsubmission "bashart/backend/foundation/submission"
)

// SubmissionSnapshot 是泛化提交快照（单一真源在 foundation/submission），
// canvas 只别名引用，不另造等价类型。
type SubmissionSnapshot = fsubmission.Submission

// Surface 是写入来源标注。user / program / agent 三个操作面同级：
// 同一条写路径（Write.Apply）、同一套字段声明校验、同一个回执与冲突语义。
//
// Surface 只说明"这次写入从哪个面来"，既不是权限依据，也不改变写语义：
//   - 能不能写这块画布由 Authorizer 判；
//   - 某个字段是否属于这个面，由字段声明（node 包）的 Readers / Writers 判。
type Surface string

const (
	// SurfaceUser 是前端操作面（人）。
	SurfaceUser Surface = "user"
	// SurfaceProgram 是回写操作面（task 结果、转换作业等程序写入）。
	SurfaceProgram Surface = "program"
	// SurfaceAgent 是 agent 操作面，与 user / program 同级；工具目录与编排随 agent 批次接入。
	SurfaceAgent Surface = "agent"
)

// Valid 报告 surface 是否是已声明的操作面。
func (s Surface) Valid() bool {
	switch s {
	case SurfaceUser, SurfaceProgram, SurfaceAgent:
		return true
	}
	return false
}

// FieldOp 是一条字段写入的动作类型。只有一个字段动作的空间：set 写入该字段行，
// unset 删除该字段行。零值等价于 set（线格式允许省略）。
type FieldOp string

const (
	// FieldOpSet 写入（或覆盖）一个字段行。
	FieldOpSet FieldOp = "set"
	// FieldOpUnset 删除一个字段行；对不存在的字段行是幂等空操作。
	FieldOpUnset FieldOp = "unset"
)

// Valid 报告 op 是否是已声明的字段动作；零值视为 set。
func (o FieldOp) Valid() bool {
	switch o {
	case "", FieldOpSet, FieldOpUnset:
		return true
	}
	return false
}

// IsUnset 报告该动作是否删除字段行（零值即 set）。
func (o FieldOp) IsUnset() bool { return o == FieldOpUnset }

// Cursor 是不透明游标。客户端不得解析、不得当 revision 用；
// 编码与解析只在服务端（见 NewCursor / ParseCursor）。
type Cursor string

// Principal 是写入 / 读取主体，直接消费 identity 铸造的身份类型（单一真源在
// foundation/identity）。它只能由认证边界铸造，任何实现都不得从请求正文、metadata
// 或持久行反推 Principal。canvas 不投影、不翻译，只按 UserID 定位 owner scope。
type Principal = identity.Principal

// Read 是读门面。消费方按需只取自己用到的方法（Go 结构化接口），不持有三合一对象。
type Read interface {
	// Canvas 装配整块画布的节点视图。越权或画布不存在都返回 reason=entity_deleted，
	// 不用 403，避免存在性侧信道。
	Canvas(ctx context.Context, p Principal, canvasID string) (View, error)
	// History 按 revision 升序分页返回已应用命令。零事件不等于已追平，
	// 追平必须核对 Page.Head。
	History(ctx context.Context, p Principal, canvasID string, cur Cursor) (Page, error)
}

// Write 是写门面。一条 Command = 一个 op = 一次 Apply，是画布唯一的写入口。
// 没有"整份保存"入口，没有"文档计划"入口。
type Write interface {
	Apply(ctx context.Context, p Principal, cmd Command) (Receipt, error)
}

// Lifecycle 是画布目录与生命周期门面：当前账号下画布的列出、创建、重命名与删除。
// 它是画布行的存在性入口，不承载节点内容写入（内容仍只经 Write.Apply）。
type Lifecycle interface {
	List(ctx context.Context, p Principal) ([]CanvasSummary, error)
	Create(ctx context.Context, p Principal, title string) (CanvasCreated, error)
	Rename(ctx context.Context, p Principal, canvasID, title string) (CanvasSummary, error)
	Delete(ctx context.Context, p Principal, canvasID string) error
	// SummariesByIDs 按 ID 批量取当前账号下未软删画布摘要；失配 / 越权 / 已软删的
	// ID 不出现在结果中，避免存在性侧信道。
	SummariesByIDs(ctx context.Context, p Principal, canvasIDs []string) ([]CanvasSummary, error)
}

// ResourceReferenceCheck 是删除仲裁用的只读引用投影：某条存储资源是否仍被
// 现行画布文档引用。它不是面向用户的读面——不收 Principal、不返回内容、不授予
// 访问权；调用方（capability/assets 的删除仲裁）已先完成归属校验，这里只回答
// "能不能安全地物理删除"。
//
// 当前画布数据模型里唯一落库的资源级引用事实是活节点的 runtime.outputs[]
// （Output.AssetID 由回写写入任务产出的 resource id）；软删节点与软删画布不算引用。
// 槽位 asset 源因归属端口未接保持 fail-closed（W-07），不承载资产引用；资产版本钉住
// 由 assets 自己的 CatalogReferenced 保护。
//
// 任何持久层或形状错误都返回 error，不得降级成 false：删除仲裁据此 fail-closed。
type ResourceReferenceCheck interface {
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}

// Subscribe 是订阅门面，形状已冻结：订阅事件是安装变更的唯一权威，
// 回执 changes[] 只作 ACK / 水位提示。
//
// 语义（AGENTS.md §8.2 / 04-connection-projection.md §3.5）：
//   - 变更权威是命令日志（Store.History），ChangeSource 只负责唤醒；订阅实现每次唤醒
//     都回命令日志追平，不信任唤醒载荷；
//   - 空游标 = 从当前 head 起"只看新变更"（不静默从头重放整条历史）；非空游标 = 从该
//     游标之后续读；游标不可解析或超前 head 返回 invalid_command + subcode=cursor_invalid
//     （调用方显式报错或从 Read.Canvas 冷启动，服务端不替他决定）；
//   - 追平到 head 后发一帧空 Ops 的水位帧（Revision=Head，Cursor=rev:Head，Final=true）：
//     零事件 ≠ 已追平，客户端核对水位帧的 revision 即权威 head；
//   - 一帧 = 一条已应用命令（Final 恒为 true）；ctx 取消返回的 channel 被关闭。
type Subscribe interface {
	Changes(ctx context.Context, p Principal, canvasID string, cur Cursor) (<-chan Change, error)
}

// Submission 是只读提交视图门面：把某个可生成节点装配成泛化提交快照
// （内容 + 有序设定 + ref1..N + fingerprint）。它不是写入口：装配不落库、不调 task；
// 提交由 HTTP 面（或 POST /tasks）取这份快照交给 task 控制面。画布语义留在域内，
// 出域形状是 foundation/submission 的 Submission（不含画布字段名）。
type Submission interface {
	View(ctx context.Context, p Principal, canvasID, nodeID string) (SubmissionView, error)
}

// Writeback 是运行态回写门面：program 面把 task 终态写成一条画布命令
// （outputs 追加、currentOutputId 带 BaseVersion CAS 改指向、status/error/lastTaskId）。
// 它不 import task / generation：入参 TaskResult 是 canvas 自己的值类型，
// 由装配层的 task 结果 sink 做一次纯值映射后调用。
type Writeback interface {
	ApplyResult(ctx context.Context, p Principal, result TaskResult) (Receipt, error)
}

// Command 是唯一写形状，也是 op 的线格式：一条 Command 分配一个 OpID 与一个画布级 revision。
type Command struct {
	// CanvasID 是目标画布。命令是画布作用域内的操作，适配层从路径参数填入；
	// 域内只有写核用它定位目标，其余字段都不含画布身份。
	CanvasID string `json:"canvasId"`
	// Surface 是来源标注（user | program | agent），不参与权限判断。
	Surface Surface `json:"surface"`
	// OpID 是幂等键：同 OpID 且命令体一致返回原回执，体不同则 operation_id_reused。
	OpID string `json:"opId"`
	// BaseRevision 是客户端看到的画布版本。只有 creates / deletes 这类结构操作
	// 用它判基线失效（revision_mismatch）；字段写入永不因基线不符被拒（LWW）。
	BaseRevision int64 `json:"baseRevision"`
	// Creates 新建节点。节点 id 由服务端分配，初始字段在 Fields 里给。
	Creates []NodeCreate `json:"creates"`
	// Deletes 软删节点 id。删除 frame / submap 时其 scopeId 下子节点同批软删（只一层）。
	Deletes []string `json:"deletes"`
	// FieldWrites 字段级写入。Path 必须是字段声明里的扁平 key。
	FieldWrites []FieldWrite `json:"fieldWrites"`
}

// NodeCreate 是一次节点新建。type 与 id 是节点身份，不可作为字段写入。
type NodeCreate struct {
	// Type 是节点类型，必须在 node 的声明表里。
	Type string `json:"type"`
	// Fields 是初始字段（扁平 key → 值），按声明校验写法与面归属。
	Fields map[string]json.RawMessage `json:"fields"`
}

// FieldWrite 是一条字段级写入。
type FieldWrite struct {
	// NodeID 是目标节点；必须已存在且未软删（本批不接受同一命令内新建的节点）。
	NodeID string `json:"nodeId"`
	// Path 是扁平暴露 key（"content" / "x" / "scopeId"），不接受 "content.text" 这类存储路径。
	Path string `json:"path"`
	// Op 只有 set / unset，零值即 set。
	Op FieldOp `json:"op"`
	// Value 是字段值；unset 时忽略。
	Value json.RawMessage `json:"value"`
	// BaseVersion 是字段写入的基线版本（客户端 / 回写侧看到该字段时的行版本）：
	// 过期时由写核按 superseded 规则回报事后通知；它不是通用拒绝条件，字段写入仍按
	// LWW 生效。唯一以它做硬性 CAS 拒绝的是 currentOutputId 改指向（pointer_cas）。
	BaseVersion int64 `json:"baseVersion"`
}

// View 是一块画布的节点视图。字段行是唯一真源，View 每次由字段行装配，不回写。
type View struct {
	CanvasID string     `json:"canvasId"`
	Revision int64      `json:"revision"`
	Nodes    []NodeView `json:"nodes"`
}

// NodeView 是一个节点的装配视图。三组 map 只是按字段声明 Domain 分组的摆放位置，
// key 与 Command.Path 同名（扁平 key），不出现 "settings.ratio" 这类前缀。
type NodeView struct {
	ID string `json:"id"`
	// Type 是节点类型，节点身份的一部分，不可变。
	Type    string `json:"type"`
	Version int64  `json:"version"`
	// Fields 是 Domain=structural|content 的字段（含 x / y / width / height / locked / scopeId）。
	Fields map[string]json.RawMessage `json:"fields"`
	// Settings 是 Domain=setting 的字段。
	Settings map[string]json.RawMessage `json:"settings"`
	// Runtime 是 Domain=runtime 的字段，只读：只由 program 面回写。
	Runtime map[string]json.RawMessage `json:"runtime"`
}

// Receipt 是一次写应用的结算。changes[] 只作 ACK / 水位提示，安装依据是订阅事件。
type Receipt struct {
	// Revision 是本命令分配的画布级版本（单调）。
	Revision int64 `json:"revision"`
	// Changes 是本次安装的变更集；幂等重放返回原回执，不伪造新 changes。
	Changes []ChangeOp `json:"changes"`
	// Conflicts 只表达两类事：superseded（事后通知，写入已生效）与结构不变量冲突。
	Conflicts []Conflict `json:"conflicts"`
}

// ChangeType 是变更集里的操作类型。
type ChangeType string

const (
	// ChangeNodeUpsert 表示节点出现或字段发生变化。
	ChangeNodeUpsert ChangeType = "node.upsert"
	// ChangeNodeDelete 表示节点被软删。
	ChangeNodeDelete ChangeType = "node.delete"
)

// SettingNote 是一条切模型归一（reconcile）的回执标注：node.Note 的 wire DTO。
// Reason 取 capability_reconcile / missing_required，值与 node 的 note 常量一致。
type SettingNote struct {
	Reason string `json:"reason"`
	Field  string `json:"field"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// ChangeOp 是变更集的安装单位。
type ChangeOp struct {
	// Seq 是这次安装对应的画布 revision。
	Seq int64 `json:"seq"`
	// Type 只有 node.upsert / node.delete。
	Type ChangeType `json:"type"`
	// NodeID 是目标节点。
	NodeID string `json:"nodeId"`
	// NodeType 是节点类型，node.upsert 时必带：节点身份不可变，客户端据此安装新节点。
	NodeType string `json:"nodeType,omitempty"`
	// Fields 是本次写入生效的字段（扁平 key → 值）。
	Fields map[string]json.RawMessage `json:"fields,omitempty"`
	// Unset 是本次被删除的字段 key。
	Unset []string `json:"unset,omitempty"`
	// Notes 是本次写入里由切模型归一产生的回执标注（omitempty 保持 wire 兼容；
	// 幂等重放返回原回执，标注不重新生成、不带时间戳）。
	Notes []SettingNote `json:"notes,omitempty"`
}

// ConflictType 是冲突 / 通知的类型。
type ConflictType string

const (
	// ConflictSuperseded 是事后通知：本写入覆盖了一个比 BaseVersion 更新的字段值
	// （含回写侧 outputs[] 追加）。写入已生效，不改变已发生的事实，只提示"你写的基线已经不是最新"。
	ConflictSuperseded ConflictType = "superseded"
	// ConflictScope 是结构性冲突：scopeId 归属移动违反 frame / submap 互斥与不嵌套约束。
	ConflictScope ConflictType = "scope_conflict"
	// ConflictRef 是结构性冲突：参考/关联槽位图不变量违规（自连 / 成环 / 重复来源 / 源缺失或已删）。
	ConflictRef ConflictType = "ref_conflict"
	// ConflictPointerCAS 是结构性冲突：运行态指针（currentOutputId）改指向时 CAS 不一致。
	ConflictPointerCAS ConflictType = "pointer_cas"
)

// Conflict 是一条冲突或通知明细。
type Conflict struct {
	Type          ConflictType `json:"type"`
	NodeID        string       `json:"nodeId,omitempty"`
	Path          string       `json:"path,omitempty"`
	ServerVersion int64        `json:"serverVersion,omitempty"`
	// ClientBaseVersion 是写入方上送的基线版本（观测值）。
	ClientBaseVersion int64 `json:"clientBaseVersion,omitempty"`
}

// Change 是一帧订阅事件。订阅是安装变更的唯一权威。
// Ops 为空的帧是水位帧：只确认"已追平到 Revision 这一 head"，不含任何变更。
type Change struct {
	// Cursor 不透明，客户端不得解析、不得当 revision 用；断线用 after=<cursor> 续读。
	Cursor Cursor `json:"cursor"`
	// Revision 是本帧承载的最大画布版本。
	Revision int64 `json:"revision"`
	// Final 标注一个批次是否收尾；本阶段一条命令一个批次，恒为 true。
	Final   bool       `json:"final"`
	Surface Surface    `json:"surface"`
	Ops     []ChangeOp `json:"ops"`
}

// Page 是一页已应用命令（历史），Head 是权威水位。
type Page struct {
	Items      []HistoryItem `json:"items"`
	NextCursor Cursor        `json:"nextCursor"`
	// Head 是画布当前 revision。零事件不等于已追平：必须核对 Head。
	Head int64 `json:"head"`
}

// HistoryItem 是一条已应用命令。
type HistoryItem struct {
	Revision int64      `json:"revision"`
	Surface  Surface    `json:"surface"`
	Ops      []ChangeOp `json:"ops"`
}
