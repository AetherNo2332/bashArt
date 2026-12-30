package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"bashart/backend/foundation/identity"
)

// 端口实现方的契约级错误。它们描述的是"持久层发生了什么"，
// 由实现方返回、由 canvas 的写核翻译成 wire reason，不直接出网。
var (
	// ErrNotFound 表示画布不存在。读面把它翻译成 reason=entity_deleted。
	ErrNotFound = errors.New("canvas: canvas not found")
	// ErrStaleRevision 表示提交时画布 revision 已不是 Tx.BaseRevision。
	// 实现必须在单事务内以 CAS 方式校验，冲突时整个事务不生效。
	ErrStaleRevision = errors.New("canvas: canvas revision moved")
	// ErrOpIDTaken 表示该 op_id 已被记录过。实现必须保证 op_id 在画布内唯一，
	// 由写核回读原回执并做幂等判定。
	ErrOpIDTaken = errors.New("canvas: operation id already recorded")
	// ErrCapabilityUnavailable 表示模型能力不可解析（能力目录不可用 / 查不到该模型）。
	// 写核据此 fail-closed：整条切模型命令失败，不保留"不知道支不支持"的草稿值。
	ErrCapabilityUnavailable = errors.New("canvas: model capability unavailable")
)

// Store 是 canvas 唯一的持久能力端口（字段行 + 命令日志）。
//
// 一条能力轴：画布状态的原子持久化。实现方（modules/canvas/store 或共享基础设施）
// 只认字符串路径与 json.RawMessage 行，不认识节点语义、不 import 任何业务子包。
//
// ownerScope 是每个方法的**第一定位维度**：归属范围 = 拥有该画布的账号 ID（与
// identity.Principal.UserID 同值）。所有读写都必须在 ownerScope 边界内定位，物理
// 主键为复合键 (owner_scope, canvas_id)。这样归属判定下沉为一次索引命中——取数与
// 隔离合并，不再依赖"先取行再比对 owner"。canvas 域不自己产生或解释 ownerScope，
// 它来自调用方 Principal.UserID（由认证边界铸造的 identity.Principal，canvas 直接消费，
// 不投影、不翻译）。传入空 ownerScope 时实现方必须拒绝（fail-closed），不得退化成跨账号查询。
//
// 硬约束：
//   - Snapshot 必须是**一致读**：画布行、节点行、字段行来自同一个读快照；
//   - Commit 必须是**单事务**：revision CAS、op_id 唯一、节点 / 字段写入、命令日志要么全生效要么全不生效；
//   - Commit 的写定位同样带 ownerScope：CAS 与 op_id 唯一都只在 (owner_scope, canvas_id) 内成立；
//   - History 只回放已应用命令，按 revision 升序，Head 取画布当前 revision；
//   - 实现方不得把 ORM 类型、DB 句柄或 DDL 暴露给 canvas。
type Store interface {
	// Snapshot 一次读出 (ownerScope, canvasID) 的一致快照（含已软删的节点行，由调用方决定如何用）。
	Snapshot(ctx context.Context, ownerScope, canvasID string) (CanvasSnapshot, error)
	// Commit 在一个事务内应用 tx：校验画布 revision 与 tx.BaseRevision 一致（否则 ErrStaleRevision）、
	// 校验 op_id 未被占用（否则 ErrOpIDTaken）、写节点与字段行、推进画布 revision、记录命令日志与回执。
	// 全部写只在 ownerScope 边界内定位；越界或空 scope 必须拒绝。
	Commit(ctx context.Context, ownerScope string, tx Tx) error
	// Command 按 (ownerScope, canvasID, op_id) 读已记录的命令（幂等判定用）；第二个返回值为是否存在。
	Command(ctx context.Context, ownerScope, canvasID, opID string) (CommandRecord, bool, error)
	// History 从 cur 之后按 revision 升序返回至多 limit 条已应用命令，并带上权威 Head。
	History(ctx context.Context, ownerScope, canvasID string, cur Cursor, limit int) (Page, error)
}

// OutputFieldRow 是 OutputFieldRows 返回的一行活节点字段：节点类型决定该字段的声明
// 形状，Value 是该字段的原始 JSON 值，由域内按声明严格解析。
type OutputFieldRow struct {
	NodeType string
	Value    json.RawMessage
}

// ReferenceSource 是删除仲裁引用投影的持久读端口（一条独立能力轴：跨 owner 的
// 引用存在性读）。它不服务用户读面：Store / Directory 的 ownerScope 边界仍是对用户
// 读写的唯一口径，本端口只回答"现行画布文档里有没有仍指向某存储资源的字段行"。
//
// 它返回所有未软删画布上、未软删节点的、位于 path 的字段行（node_type + 原始值）；
// path 由调用方从 node 的字段声明派生。不返回整块画布内容，不做授权，也不写状态。
type ReferenceSource interface {
	OutputFieldRows(ctx context.Context, path string) ([]OutputFieldRow, error)
}

// Directory 是画布目录 / 生命周期的持久能力端口（一条能力轴：画布行的存在与元数据）。
//
// 所有方法按 ownerScope 边界定位（ownerScope = Principal.UserID），空 ownerScope 必须拒绝
// （fail-closed）；Rename / Delete 找不到未软删画布时返回 ErrNotFound。List 只返回未软删
// 画布，NodeCount 统计未软删节点数。时间戳（now）由域内生命周期入口生成后传入，存储层不自造时间。
type Directory interface {
	List(ctx context.Context, ownerScope string) ([]CanvasSummary, error)
	Create(ctx context.Context, ownerScope, canvasID, title, now string) (CanvasSummary, error)
	Rename(ctx context.Context, ownerScope, canvasID, title, now string) (CanvasSummary, error)
	Delete(ctx context.Context, ownerScope, canvasID, now string) error
	// SummariesByIDs 按 ID 批量取未软删画布摘要；归属范围锁定 ownerScope，
	// 失配 / 已软删 / 不属于本账号的 ID 不出现在结果中（不泄露存在性）。
	SummariesByIDs(ctx context.Context, ownerScope string, canvasIDs []string) ([]CanvasSummary, error)
}

// TargetCanvas 是 canvas 传给身份授权器的目标种类。identity 的授权是 kind 白名单制，
// 装配层须把 "canvas" 注册进 identity scopes；canvas 只声明这个常量，不维护第二份清单。
const TargetCanvas = "canvas"

// Authorizer 是唯一的授权端口（单方法窄端口，fail-closed）。
//
// 签名与 identity.TargetAuthorizer.Authorize 逐字一致：Principal / AccessRequest /
// Capability 都是 foundation/identity 的别名。因此 identity.Module 天然满足本端口，
// 由 assembly 直接注入，无需任何 Principal 投影或 Grant 翻译适配器。canvas 只负责
// 按读/写语义构造 AccessRequest（Kind=TargetCanvas, Capability=read|write,
// Owners=[principal.UserID], TargetID=canvasID）；主体铸造、kind 注册、owner 判定与
// 账号状态回读全部归 identity。任何 error（含账号状态不可读）都算拒绝。
type Authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, request identity.AccessRequest) error
}

// ChangeSink 是变更通知端口：把"某块画布有新的已提交变更"通知订阅方。
//
// 它只负责唤醒，不承担变更权威——权威是命令日志（Store.Command / Store.History），
// 订阅方按日志追平。因此 Publish 失败不会让一次已提交的写入变成失败；
// 实现方（eventbus 适配器）不得在 canvas 里新增事件表。
type ChangeSink interface {
	Publish(ctx context.Context, canvasID string, c Change) error
}

// ChangeSource 是订阅唤醒端口：等待某块画布"有新已提交变更"的唤醒信号。
//
// 一条能力轴：只唤醒、不携带权威数据；channel 可以合并多条唤醒（容量 1 的合并语义），
// 订阅方醒来后用 Store.History 从游标追平。返回的 channel 在 ctx 结束或源关闭时关闭；
// 实现方（eventbus 适配器）不得在 canvas 里新增事件表。
type ChangeSource interface {
	Watch(ctx context.Context, canvasID string) (<-chan struct{}, error)
}

// ---- 模型能力目录（ModelCatalog）端口与同形 DTO ----
//
// node 包 import 本包（Surface 类型），本包不能 import node，否则构成循环依赖。
// 因此这里声明与 node.Capability 同形的纯值 DTO：无方法、无 ORM tag、无可变状态。
// assembly 适配器把 logicalmodel 已发布能力规格映射成 api.ModelCapability；
// write 包把它翻译成 node.Capability 供 node 的纯函数消费。换能力包只改适配器。

// ModelOption 是一个枚举值连同展示元数据（08 §4.4）。
type ModelOption struct {
	Value    string
	Label    string
	Scene    string
	Language string
}

// ModelOptionCapability 是一个 A 类设定键的能力。
type ModelOptionCapability struct {
	Values   []string
	Options  []ModelOption
	Min      *float64
	Max      *float64
	Step     *float64
	Default  string
	Required bool
}

// ModelInputCapability 是参考素材侧的能力约束。
type ModelInputCapability struct {
	MinReferences int
	MaxReferences int
	MaxBytes      int64
	MaxDuration   float64
	Roles         []string
}

// ModelCapability 是某模型在 canvas2 的能力快照（与 node.Capability 同形）。
type ModelCapability struct {
	ModelID          string
	Mode             string
	Options          map[string]ModelOptionCapability
	Inputs           ModelInputCapability
	Operations       []string
	DefaultOperation string
}

// ModelCatalog 是一条窄能力轴：按模型 ID 解析该模型在 canvas2 的能力事实。
// 任何无法判定的情况（目录不可用、模型未登记、规格损坏）都返回 error，
// 由写核翻译成 reason=capability_unavailable（fail-closed，不降级放行）。
type ModelCatalog interface {
	Capabilities(ctx context.Context, modelID string) (ModelCapability, error)
}

// Deps 是 canvas 域的外部能力清单。字段数 = 真实外部能力条数，一条能力轴一个端口。
type Deps struct {
	Store        Store
	Directory    Directory
	References   ReferenceSource
	Authorizer   Authorizer
	ChangeSink   ChangeSink
	ChangeSource ChangeSource
	// Now 是业务时钟注入：目录行 CreatedAt / UpdatedAt 由域内经本端口生成，
	// 存储层不自造时间；测试注入固定时钟以复现时间戳。装配层必须注入，
	// nil 按 fail-closed 拒绝（wiring 错误，不保留 nil 回退）。
	Now func() time.Time
	// Catalog 是模型能力目录端口。装配层应始终注入；缺省时写核在遇到
	// settings.model 变更时通过恒失败兜底返回 capability_unavailable（fail-closed）。
	// 构造期不硬拒，是为兼容尚未接入生成能力的纯画布部署与其它构造点。
	Catalog ModelCatalog
}

// Validate 是 fail-closed 的装配校验：任一端口缺失即拒绝构造，
// 不存在"放行所有人"或"先跑起来再说"的降级路径。
func (d Deps) Validate() error {
	if d.Store == nil {
		return errors.New("canvas: Deps.Store 未注入")
	}
	if d.Directory == nil {
		return errors.New("canvas: Deps.Directory 未注入")
	}
	if d.References == nil {
		return errors.New("canvas: Deps.References 未注入（删除仲裁引用投影必须 fail-closed）")
	}
	if d.Authorizer == nil {
		return errors.New("canvas: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	if d.ChangeSink == nil {
		return errors.New("canvas: Deps.ChangeSink 未注入")
	}
	if d.ChangeSource == nil {
		return errors.New("canvas: Deps.ChangeSource 未注入")
	}
	if d.Now == nil {
		return errors.New("canvas: Deps.Now 未注入（业务时钟必须 fail-closed）")
	}
	// Catalog 不在构造期硬拒：缺它只影响"切模型归一"这一条能力轴，
	// 写核在该轴被触发时 fail-closed（reason=capability_unavailable），
	// 不带模型变更的纯画布写入不受影响。装配层应始终注入真实实现。
	return nil
}
