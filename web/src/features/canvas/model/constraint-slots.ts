import type { NodeType, Slot, SlotRecord } from './types'
import { offeredKindOfType, slotDeclarationFor } from './field-declarations'

/**
 * 槽位绑定的本地预检（纯函数、零 IO、无 React）。
 *
 * 镜象后端 `constraint` 引擎在写入期可由本地快照判定的不变量；服务端写核仍是唯一权威。
 * 规则全部来自字段声明的 `ref` 块与类型级 `offers`，本文件不手写类型 / 字段清单，
 * 未知类型 / 缺声明一律 fail-closed。
 */

export type SlotBindingReason =
  | 'self_loop'
  | 'target_missing_or_deleted'
  | 'node_locked'
  | 'slot_kind_not_accepted'
  | 'offered_kind_unknown'
  | 'slot_limit_reached'
  | 'duplicate_source'
  | 'cycle'
  | 'role_not_allowed'
  | 'source_type_not_allowed'

export type SlotBindingResult = { ok: true } | { ok: false; reason: SlotBindingReason }

export interface BindingSource {
  nodeId: string
  type: NodeType
}

export interface BindingTarget {
  nodeId: string
  type: NodeType
  locked: boolean
}

export interface SlotBindingInput {
  source: BindingSource
  target: BindingTarget | undefined
  candidate: Slot
  targetSlots: SlotRecord
  /** 现有全图槽位（nodeId → slots），供重复来源与成环判定；缺省按空图处理。 */
  graph?: ReadonlyMap<string, SlotRecord>
}

function sourceIdentity(source: Slot['source']): string {
  switch (source.type) {
    case 'node':
      return source.nodeId
    case 'asset':
      return source.assetId
    case 'literal':
      return source.literal
    case 'empty':
      return ''
  }
}

/** 现有图：槽位挂在目标 T、源为 S → 边 S→T（与 selectors 投影方向一致）。 */
function existingAdjacency(graph: ReadonlyMap<string, SlotRecord>): Map<string, string[]> {
  const adj = new Map<string, string[]>()
  for (const [targetId, slots] of graph) {
    for (const slot of Object.values(slots)) {
      if (slot.source.type !== 'node') continue
      const next = adj.get(slot.source.nodeId) ?? []
      next.push(targetId)
      adj.set(slot.source.nodeId, next)
    }
  }
  return adj
}

function reachesCycle(adj: Map<string, string[]>, from: string, to: string): boolean {
  const visiting = new Set<string>()
  const done = new Set<string>()
  const dfs = (node: string): boolean => {
    if (node === to) return true
    if (done.has(node)) return false
    if (visiting.has(node)) return false
    visiting.add(node)
    for (const next of adj.get(node) ?? []) {
      if (dfs(next)) return true
    }
    visiting.delete(node)
    done.add(node)
    return false
  }
  return dfs(from)
}

/**
 * 评估一次「源节点 → 目标节点」的槽位绑定是否可落。
 * 返回判别联合：可落 `{ ok: true }`；不可落带机器可读 reason，不用 boolean / null。
 */
export function evaluateSlotBinding(input: SlotBindingInput): SlotBindingResult {
  const { source, target, candidate, targetSlots, graph } = input

  if (!target) return { ok: false, reason: 'target_missing_or_deleted' }
  if (source.nodeId === target.nodeId) return { ok: false, reason: 'self_loop' }
  if (target.locked) return { ok: false, reason: 'node_locked' }

  // 源类型 offers 必须登记且与槽位 Kind 相符；未登记 / 不符 fail-closed。
  const offered = offeredKindOfType(source.type)
  if (offered === undefined || offered !== candidate.kind) {
    return { ok: false, reason: 'offered_kind_unknown' }
  }

  const slotDecl = slotDeclarationFor(target.type)
  if (!slotDecl) return { ok: false, reason: 'slot_kind_not_accepted' }
  if (slotDecl.accept && !slotDecl.accept.includes(candidate.kind)) {
    return { ok: false, reason: 'slot_kind_not_accepted' }
  }

  if (slotDecl.roles && slotDecl.roles.length > 0 && !slotDecl.roles.includes(candidate.role)) {
    return { ok: false, reason: 'role_not_allowed' }
  }

  const allowedSources = slotDecl.sources ?? []
  if (!allowedSources.includes(candidate.source.type)) {
    return { ok: false, reason: 'source_type_not_allowed' }
  }
  // asset 源本轮未接归属校验，fail-closed；literal 仅限 text 槽位。
  if (candidate.source.type === 'asset') {
    return { ok: false, reason: 'source_type_not_allowed' }
  }
  if (candidate.source.type === 'literal' && candidate.kind !== 'text') {
    return { ok: false, reason: 'source_type_not_allowed' }
  }

  // 重复来源：同 Kind + 同来源身份 + 同 Role。
  const identity = sourceIdentity(candidate.source)
  const duplicate = Object.values(targetSlots).some(
    (existing) =>
      existing.kind === candidate.kind &&
      existing.role === candidate.role &&
      sourceIdentity(existing.source) === identity,
  )
  if (duplicate) return { ok: false, reason: 'duplicate_source' }

  // 槽位上限（0 = 不限）。
  const max = slotDecl.max ?? 0
  if (max > 0 && Object.keys(targetSlots).length >= max) {
    return { ok: false, reason: 'slot_limit_reached' }
  }

  // 成环：新增边 source→target；若 target 沿现有边能回到 source 即成环。
  if (graph && reachesCycle(existingAdjacency(graph), target.nodeId, source.nodeId)) {
    return { ok: false, reason: 'cycle' }
  }

  return { ok: true }
}
