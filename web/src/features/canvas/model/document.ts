import type { CanvasNode, CanvasView, ChangeOp, FieldRecord, FieldValue, NodeType, Receipt, Slot, SlotRecord } from './types'

/**
 * 文档真源：规范化节点表 + 画布级 revision。
 * 只由快照（Read.Canvas）与订阅事件安装；回执 changes 只作 ACK，不参与安装。
 */
export interface CanvasDocument {
  canvasId: string
  revision: number
  nodes: Record<string, CanvasNode>
}

// D-CANVAS-09 KNOWN_TYPES 仍手写，字段表已收敛；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
const KNOWN_TYPES: ReadonlySet<string> = new Set([
  'text',
  'draw',
  'image',
  'video',
  'audio',
  'convert',
  'frame',
  'submap',
])

export function parseNodeType(raw: string): NodeType {
  return KNOWN_TYPES.has(raw) ? (raw as NodeType) : 'unknown'
}

export function emptyDocument(canvasId: string): CanvasDocument {
  return { canvasId, revision: 0, nodes: {} }
}

/**
 * 从 `fields.references`（槽位 map JSON）解析槽位记录。
 * 形状非法的条目跳过（服务端写核是唯一权威；本地快照不猜测补全）。
 */
export function slotsFromReferences(value: FieldValue | undefined): SlotRecord {
  if (value === null || value === undefined || Array.isArray(value) || typeof value !== 'object') {
    return {}
  }
  const record = value as Record<string, unknown>
  const slots: SlotRecord = {}
  for (const [id, entry] of Object.entries(record)) {
    const slot = parseSlot(entry)
    if (slot) slots[id] = slot
  }
  return slots
}

function parseSlot(entry: unknown): Slot | null {
  if (typeof entry !== 'object' || entry === null || Array.isArray(entry)) return null
  const fields = entry as Record<string, unknown>
  const kind = typeof fields.kind === 'string' ? fields.kind : null
  if (!kind) return null
  const sourceRaw = fields.source
  if (typeof sourceRaw !== 'object' || sourceRaw === null || Array.isArray(sourceRaw)) return null
  const sourceFields = sourceRaw as Record<string, unknown>
  const sourceType = typeof sourceFields.type === 'string' ? sourceFields.type : ''
  let source: Slot['source']
  switch (sourceType) {
    case 'node':
      source = { type: 'node', nodeId: typeof sourceFields.nodeId === 'string' ? sourceFields.nodeId : '' }
      break
    case 'asset':
      source = {
        type: 'asset',
        assetId: typeof sourceFields.assetId === 'string' ? sourceFields.assetId : '',
        assetVersion: typeof sourceFields.assetVersion === 'number' ? sourceFields.assetVersion : 0,
      }
      break
    case 'literal':
      source = { type: 'literal', literal: typeof sourceFields.literal === 'string' ? sourceFields.literal : '' }
      break
    case 'empty':
      source = { type: 'empty' }
      break
    default:
      return null
  }
  return {
    kind: kind as Slot['kind'],
    label: typeof fields.label === 'string' ? fields.label : '',
    role: typeof fields.role === 'string' ? fields.role : '',
    source,
  }
}

export function documentFromView(view: CanvasView): CanvasDocument {
  const nodes: Record<string, CanvasNode> = {}
  for (const node of view.nodes) {
    nodes[node.id] = { ...node, slots: slotsFromReferences(node.fields['references']) }
  }
  return { canvasId: view.canvasId, revision: view.revision, nodes }
}

function mergeRecord<T extends Record<string, unknown>>(
  base: T,
  patch: Record<string, unknown> | undefined,
): T {
  if (!patch) return base
  const next: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(patch)) {
    // 字段级 unset 的安装口径：显式 null 视为删除该字段行。
    if (value === null) delete next[key]
    else next[key] = value
  }
  return next as T
}

export interface ApplyOpsResult {
  document: CanvasDocument
  /** 安装失败的 op 描述；非空表示整批不得确认水位。 */
  failures: string[]
  /** 被本次变更触碰的字段 key（`nodeId:path`），供本地草稿保护判断。 */
  touched: string[]
}

/**
 * 应用一批变更 op。**原子**：任一 op 无法安装则返回原文档并列出失败，
 * 不留下"部分应用"的中间态（消费侧不变量 ⑥）。
 */
export function applyChangeOps(document: CanvasDocument, ops: readonly ChangeOp[]): ApplyOpsResult {
  let nodes = document.nodes
  const failures: string[] = []
  const touched = new Set<string>()

  for (const op of ops) {
    if (op.type === 'node.notice') continue

    if (op.type === 'node.delete') {
      if (!nodes[op.nodeId]) continue
      const next = { ...nodes }
      delete next[op.nodeId]
      nodes = next
      continue
    }

    const existing = nodes[op.nodeId]
    if (!existing) {
      if (!op.nodeType) {
        failures.push(`node.upsert ${op.nodeId}: missing nodeType`)
        continue
      }
      const createdFields: FieldRecord = mergeRecord({}, op.fields)
      const created: CanvasNode = {
        id: op.nodeId,
        type: op.nodeType,
        rawType: op.nodeType,
        scopeId: op.scopeId ?? null,
        version: op.version ?? 1,
        fields: createdFields,
        settings: mergeRecord({}, op.settings),
        runtime: mergeRecord({}, op.runtime),
        slots: slotsFromReferences(createdFields['references']),
      }
      nodes = { ...nodes, [op.nodeId]: created }
      for (const key of Object.keys(op.fields ?? {})) touched.add(`${op.nodeId}:${key}`)
      continue
    }

    const updatedFields = mergeRecord(existing.fields, op.fields)
    const updated: CanvasNode = {
      ...existing,
      version: op.version ?? existing.version + 1,
      scopeId: op.scopeId === undefined ? existing.scopeId : op.scopeId,
      fields: updatedFields,
      settings: mergeRecord(existing.settings, op.settings),
      runtime: mergeRecord(existing.runtime, op.runtime),
      slots: slotsFromReferences(updatedFields['references']),
    }
    nodes = { ...nodes, [op.nodeId]: updated }
    for (const key of Object.keys(op.fields ?? {})) touched.add(`${op.nodeId}:${key}`)
  }

  if (failures.length > 0) {
    return { document, failures, touched: [] }
  }
  // 通知类 / 未命中任何节点的批次保持原文档引用：订阅者按切片选择器比较不会重渲染。
  if (nodes === document.nodes) {
    return { document, failures: [], touched: [...touched] }
  }
  return { document: { ...document, nodes }, failures: [], touched: [...touched] }
}

/**
 * 回执只推进 revision（水位 / 基线）与本地基线，不安装 changes。
 * 只有 `creates/deletes` 这类结构操作才可能让 revision 变化而等不到事件，
 * 因此下一次读取仍以 store 的 revision 为准，不写死 0。
 */
export function withReceiptRevision(document: CanvasDocument, receipt: Receipt): CanvasDocument {
  const revision = Math.max(document.revision, receipt.revision)
  if (revision === document.revision) return document
  return { ...document, revision }
}

export function nodeField(node: CanvasNode, key: string): unknown {
  if (key in node.fields) return node.fields[key]
  if (key in node.settings) return node.settings[key]
  if (key in node.runtime) return node.runtime[key]
  return undefined
}
