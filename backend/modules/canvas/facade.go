// Package canvas 是 canvas 域的唯一对外出口：三个门面、命令与回执形状、端口。
//
// 消费方只 import 本包，不穿层 import 子包（node / view / write / read 都是实现细节）。
// 本文件只放类型别名与常量，不含任何逻辑——装配在 module.go，语义在各子包。
package canvas

import (
	"bashart/backend/modules/canvas/api"
)

// 门面与命令形状。别名让消费方只认识本包，换实现不动调用点。
type (
	// Read 是读门面（视图 + 历史）。
	Read = api.Read
	// Write 是写门面（唯一的写入口）。
	Write = api.Write
	// Lifecycle 是画布目录与生命周期门面。
	Lifecycle = api.Lifecycle
	// CanvasSummary 是画布目录条目。
	CanvasSummary = api.CanvasSummary
	// CanvasCreated 是创建画布的返回。
	CanvasCreated = api.CanvasCreated
	// Directory 是画布目录 / 生命周期持久端口。
	Directory = api.Directory
	// Subscribe 是订阅门面（命令日志为权威，ChangeSource 只唤醒）。
	Subscribe = api.Subscribe
	// Submission 是只读提交视图门面（泛化快照，不落库）。
	Submission = api.Submission
	// Writeback 是运行态回写门面（program 面写 outputs / currentOutputId / status）。
	Writeback = api.Writeback
	// SubmissionView 是提交视图（画布本地投影 + 泛化快照）。
	SubmissionView = api.SubmissionView
	// TaskResult 是 task 终态的 canvas 本地投影。
	TaskResult = api.TaskResult
	// TaskResource 是任务终态产出的一条资源事实。
	TaskResource = api.TaskResource

	// Principal 是写入 / 读取主体，只能由认证边界铸造。
	Principal = api.Principal
	// Cursor 是不透明游标。
	Cursor = api.Cursor
	// Command 是唯一写形状（一条命令 = 一个 op = 一次 Apply）。
	Command = api.Command
	// NodeCreate 是节点新建。
	NodeCreate = api.NodeCreate
	// FieldWrite 是字段级写入。
	FieldWrite = api.FieldWrite
	// View 是画布节点视图。
	View = api.View
	// NodeView 是节点装配视图。
	NodeView = api.NodeView
	// Receipt 是写回执。
	Receipt = api.Receipt
	// Change 是一帧订阅事件。
	Change = api.Change
	// ChangeOp 是变更集单位。
	ChangeOp = api.ChangeOp
	// Conflict 是冲突 / 通知明细。
	Conflict = api.Conflict
	// Page 是历史分页（含权威 Head）。
	Page = api.Page
	// HistoryItem 是一条已应用命令。
	HistoryItem = api.HistoryItem

	// Deps 是外部能力清单（Store / Authorizer / ChangeSink）。
	Deps = api.Deps
	// Store 是持久能力端口。
	Store = api.Store
	// Authorizer 是授权端口（fail-closed，单方法窄端口，与 identity 签名一致）。
	Authorizer = api.Authorizer
	// ChangeSink 是变更通知端口。
	ChangeSink = api.ChangeSink
	// ChangeSource 是订阅唤醒端口。
	ChangeSource = api.ChangeSource

	// Reason 是机器可读失败分类。
	Reason = api.Reason
	// Error 是 canvas 的分类错误。
	Error = api.Error
)

// 授权目标种类：传给 identity 授权器的 kind（需在 identity scopes 注册）。
const TargetCanvas = api.TargetCanvas

// 操作面。
const (
	// SurfaceUser 是前端操作面。
	SurfaceUser = api.SurfaceUser
	// SurfaceProgram 是回写操作面。
	SurfaceProgram = api.SurfaceProgram
	// SurfaceAgent 是 agent 操作面。
	SurfaceAgent = api.SurfaceAgent
)

// 字段动作。
const (
	// FieldOpSet 写入字段行（缺省）。
	FieldOpSet = api.FieldOpSet
	// FieldOpUnset 删除字段行。
	FieldOpUnset = api.FieldOpUnset
)

// 变更类型。
const (
	// ChangeNodeUpsert 节点出现或字段变化。
	ChangeNodeUpsert = api.ChangeNodeUpsert
	// ChangeNodeDelete 节点被软删。
	ChangeNodeDelete = api.ChangeNodeDelete
)

// 冲突类型。
const (
	// ConflictSuperseded 事后通知：本写入覆盖了比基线更新的值。
	ConflictSuperseded = api.ConflictSuperseded
	// ConflictScope scopeId 归属违反 frame / submap 约束。
	ConflictScope = api.ConflictScope
	// ConflictPointerCAS 运行态指针 CAS 不一致。
	ConflictPointerCAS = api.ConflictPointerCAS
)

// 失败分类（消费方按 reason 分支，不解析错误字符串）。
const (
	// ReasonInvalidCommand 命令或字段校验不通过。
	ReasonInvalidCommand = api.ReasonInvalidCommand
	// ReasonOperationIDReused 同 opId 不同命令体。
	ReasonOperationIDReused = api.ReasonOperationIDReused
	// ReasonRevisionMismatch 结构操作基线失效。
	ReasonRevisionMismatch = api.ReasonRevisionMismatch
	// ReasonConflict 结构性不变量冲突。
	ReasonConflict = api.ReasonConflict
	// ReasonEntityDeleted 目标不存在或已删除（读面越权同此）。
	ReasonEntityDeleted = api.ReasonEntityDeleted
	// ReasonUnauthorized 写面越权。
	ReasonUnauthorized = api.ReasonUnauthorized
	// ReasonNotSupported 本阶段未支持的形状。
	ReasonNotSupported = api.ReasonNotSupported
	// ReasonCapabilityUnavailable 模型能力不可解析（fail-closed）。
	ReasonCapabilityUnavailable = api.ReasonCapabilityUnavailable
	// ReasonUnsupportedValue 设定值不在当前模型能力支持集内。
	ReasonUnsupportedValue = api.ReasonUnsupportedValue
)

// 错误子码（配合 reason 给出机器可读细分）。
const (
	// SubcodeMentionUnresolved 提示词 @ 未命中任何槽位标签或 id。
	SubcodeMentionUnresolved = api.SubcodeMentionUnresolved
	// SubcodeInvalidReference 槽位 / 引用 / 运行态值形状非法。
	SubcodeInvalidReference = api.SubcodeInvalidReference
	// SubcodeStaleBinding 槽位绑定的源已失效（源节点已删、产出缺失、资产源暂不支持）。
	SubcodeStaleBinding = api.SubcodeStaleBinding
	// SubcodeNotSubmittable 节点类型不承载生成提交。
	SubcodeNotSubmittable = api.SubcodeNotSubmittable
	// SubcodeCursorInvalid 订阅游标不可解析或超前 head。
	SubcodeCursorInvalid = api.SubcodeCursorInvalid
	// SubcodeModelMissing 节点没有选出模型。
	SubcodeModelMissing = api.SubcodeModelMissing
)

// 任务终态取值（与泛化任务状态对齐，不依赖 task 包常量）。
const (
	// TaskStatusSucceeded 任务成功：追加 outputs 并 CAS 改指向。
	TaskStatusSucceeded = api.TaskStatusSucceeded
	// TaskStatusFailed 任务失败：写 status / error，不动 outputs 指针。
	TaskStatusFailed = api.TaskStatusFailed
	// TaskStatusCanceled 任务取消：写 status，不动 outputs 指针。
	TaskStatusCanceled = api.TaskStatusCanceled
)
