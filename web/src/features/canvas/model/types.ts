/**
 * canvas 内核的规范化模型（wire 无关）。
 *
 * 立场（docs/gen2/canvas2/02 · 05）：
 * - 真源是字段，不是"节点对象"：节点是本文件里的装配视图，写入口只有 Command；
 * - 字段 key 一律扁平（`content` / `x` / `ratio`），不出现 `content.prompt`、`geometry.x`；
 * - 读面的 `edges[]` 是派生投影，没有 ID 稳定性承诺。
 */

export type Surface = 'user' | 'program' | 'agent'

/** 合同列出的节点类型。 */
// D-CANVAS-09 类型联合仍手写，字段表已收敛；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
export type KnownNodeType =
  | 'text'
  | 'draw'
  | 'image'
  | 'video'
  | 'audio'
  | 'convert'
  | 'frame'
  | 'submap'

/** 服务端返回未知类型时保留可观测性，不猜测。 */
export type NodeType = KnownNodeType | 'unknown'

/** 字段值：references 等 json 字段承载对象 / 数组；null 仅用于变更合并表达 unset。 */
export type FieldValue =
  | string
  | number
  | boolean
  | null
  | Record<string, unknown>
  | unknown[]

export type FieldRecord = Record<string, FieldValue>

export type SettingRecord = Record<string, FieldValue>

/** 运行域：只读、只由 program 回写。前端永不写入。 */
export type RuntimeRecord = Record<string, unknown>

/** 槽位 Kind 词表；scope 槽位已禁止实现，不在词表内。 */
export type SlotKind =
  | 'media.image'
  | 'media.video'
  | 'media.audio'
  | 'character'
  | 'text'

export type SlotSource =
  | { type: 'node'; nodeId: string }
  | { type: 'asset'; assetId: string; assetVersion: number }
  | { type: 'literal'; literal: string }
  | { type: 'empty' }

/** 槽位只有四个字段，不带任何生成参数（02 §5.1）。 */
export interface Slot {
  kind: SlotKind
  label: string
  role: string
  source: SlotSource
}

export type SlotRecord = Record<string, Slot>

export interface CanvasNode {
  id: string
  type: NodeType
  /** 原始 wire 类型字符串，仅用于未知类型可观测展示。 */
  rawType: string
  scopeId: string | null
  version: number
  fields: FieldRecord
  settings: SettingRecord
  runtime: RuntimeRecord
  slots: SlotRecord
}

export interface CanvasView {
  canvasId: string
  revision: number
  nodes: CanvasNode[]
}

/** 不透明游标：客户端不得解析，也不得当 revision 使用。 */
export type Cursor = string & { readonly __cursorBrand: unique symbol }

export function toCursor(value: string): Cursor {
  return value as Cursor
}

export type FieldWriteOp = 'set' | 'unset'

export interface FieldWrite {
  nodeId: string
  /** 必须是字段声明表里的扁平 key。 */
  path: string
  op: FieldWriteOp
  value?: FieldValue
  /** 观测值：本地未确认保护用，不作为服务端拒绝条件。 */
  baseVersion?: number
}

export interface NodeCreate {
  type: KnownNodeType
  /** 归属 scopeId 等结构字段一律走 fields（占位字段）；NodeCreate 与后端合同一致，无独立 scopeId。 */
  fields: FieldRecord
}

/**
 * 唯一写形状：一条 Command = 一个 op = 一次 Apply，分配一个 OpID 与一个画布级 revision。
 * 槽位写入走 `fieldWrites` 的 `references` 字段；写面不接受 edges。
 */
export interface Command {
  surface: Surface
  opId: string
  baseRevision: number
  creates: NodeCreate[]
  deletes: string[]
  fieldWrites: FieldWrite[]
}

/**
 * 切模型归一回执标注（与后端 `api.SettingNote` / `ChangeOp.Notes` 同形）。
 * - `capability_reconcile`：不支持原值 → 回退到能力 / 节点默认值；
 * - `missing_required`：无默认且必填 → 清空，需用户重新选择；
 * - `unknown`：后端新增的未知原因，保留字段与值供 UI 兜底展示。
 */
export interface SettingNote {
  reason: 'capability_reconcile' | 'missing_required' | 'unknown'
  field: string
  from?: string
  to?: string
}

/** 已安装批次里的标注（带来源节点）：供 store 层落成可关闭提示。 */
export interface AppliedSettingNote {
  nodeId: string
  note: SettingNote
}

export type ChangeOp =
  | {
      type: 'node.upsert'
      nodeId: string
      /** 远端新建节点时必须带类型，否则安装失败（不得猜测）。 */
      nodeType?: NodeType
      version?: number
      scopeId?: string | null
      fields?: FieldRecord
      settings?: SettingRecord
      runtime?: RuntimeRecord
      /** 本 op 内由切模型归一产生的标注（权威事件携带，用于提示用户哪些字段被调整）。 */
      notes?: SettingNote[]
    }
  | { type: 'node.delete'; nodeId: string }
  /** 通知类变更：只更新可观测状态，不触发全量读，也不改变字段。 */
  | { type: 'node.notice'; nodeId?: string; notice: string }

export interface ChangeBatch {
  /** 不透明游标。 */
  cursor: Cursor
  /** 服务端定序权威（画布级单调）。缺失表示该帧无法定序，安装时必须阻断水位。 */
  revision?: number
  final: boolean
  surface: Surface
  ops: ChangeOp[]
}

export type ReasonCode =
  | 'invalid_command'
  | 'operation_id_reused'
  | 'revision_mismatch'
  | 'conflict'
  | 'entity_deleted'
  | 'unauthorized'
  | 'not_supported'
  | 'capability_unavailable'
  | 'unsupported_value'

export type ReceiptConflict =
  | {
      type: 'superseded'
      nodeId: string
      path: string
      serverVersion: number
      clientBaseVersion: number
    }
  /** 结构冲突：写入已删节点 / scope 归属移动 / 运行态指针 CAS。 */
  | { type: 'structure'; nodeId: string; path?: string; reason?: ReasonCode | 'unknown' }

export interface Receipt {
  revision: number
  /** 仅 ACK / 水位提示：不是安装依据。 */
  changes: ChangeOp[]
  conflicts: ReceiptConflict[]
}

export interface HeadInfo {
  revision: number
}

/** 传输层错误：带机器可读 reason，UI 按 reason 分支，不解析 message。 */
export class CanvasTransportError extends Error {
  readonly reason: ReasonCode | 'unknown'
  readonly nodeId?: string
  readonly path?: string

  constructor(
    reason: ReasonCode | 'unknown',
    message: string,
    details?: { nodeId?: string; path?: string },
  ) {
    super(message)
    this.name = 'CanvasTransportError'
    this.reason = reason
    if (details?.nodeId !== undefined) this.nodeId = details.nodeId
    if (details?.path !== undefined) this.path = details.path
  }
}

export function isCanvasTransportError(error: unknown): error is CanvasTransportError {
  return error instanceof CanvasTransportError
}