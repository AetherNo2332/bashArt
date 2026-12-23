import { modelRefOfNode } from './model-capability'
import type { CanvasStoreState } from './store'
import type { CanvasNode, FieldValue } from './types'

/**
 * 派生视图（selectors）：纯函数，只读真源，**不写回**。
 * UI 只消费这里的结果，不在组件里按 status 推导终态或拼资源路径。
 *
 * ## 引用稳定性是硬约束
 * zustand v5 的 `useStore` 走 `useSyncExternalStore`：`getSnapshot` 必须"同一状态返回同一引用"，
 * 否则 React 每次比对都认为快照变了，订阅回调立刻再渲染 → 无限重渲染，
 * 最终抛 `Maximum update depth exceeded`（整页被路由错误边界接住）。
 *
 * `useShallow` 只能救**元素引用稳定**的数组（如 `selectNodeList` 复用节点对象）；
 * 元素本身每次新建（如 `selectEdges` 的 `{id, from, to, ...}`）时，浅比较永远不等，救不回来。
 * 因此：凡返回数组 / 对象的 selector，必须按输入引用做 memo，返回上一次的结果引用。
 */

interface RefMemo<T> {
  deps: readonly unknown[]
  value: T
}

function memoByRefs<T>(cache: RefMemo<T> | null, deps: readonly unknown[], compute: () => T): RefMemo<T> {
  if (cache && cache.deps.length === deps.length && cache.deps.every((dep, i) => dep === deps[i])) {
    return cache
  }
  return { deps, value: compute() }
}

function compareNodes(a: CanvasNode, b: CanvasNode): number {
  const ax = Number(a.fields['x'] ?? 0)
  const bx = Number(b.fields['x'] ?? 0)
  const ay = Number(a.fields['y'] ?? 0)
  const by = Number(b.fields['y'] ?? 0)
  if (ay !== by) return ay - by
  if (ax !== bx) return ax - bx
  return a.id.localeCompare(b.id)
}

let nodeListMemo: RefMemo<CanvasNode[]> | null = null

/** 排序只做一次：`document.nodes` 未变时必须返回同一个数组引用。 */
export function selectNodeList(state: CanvasStoreState): CanvasNode[] {
  const nodes = state.document.nodes
  const memo = memoByRefs(nodeListMemo, [nodes], () => Object.values(nodes).sort(compareNodes))
  nodeListMemo = memo
  return memo.value
}

export type NodeOutline = {
  id: string
  type: CanvasNode['type']
}

let outlineMemo: { nodes: Record<string, CanvasNode>; value: NodeOutline[] } | null = null

/**
 * 左工作区节点列表摘要（id + type）：只跟节点集合 / 顺序 / 类型走。
 * 节点内容或状态字段变化（本节点内容编辑、后端事件回写字段）时复用上一个数组引用，
 * 列表不重渲染——影响局限在真正改动的那一块 UI。
 */
export function selectNodeOutline(state: CanvasStoreState): NodeOutline[] {
  const nodes = state.document.nodes
  if (outlineMemo && outlineMemo.nodes === nodes) return outlineMemo.value
  const previous = outlineMemo?.value ?? []
  const sorted = selectNodeList(state)
  let same = previous.length === sorted.length
  if (same) {
    for (let i = 0; i < sorted.length; i += 1) {
      const prev = previous[i]!
      const next = sorted[i]!
      if (prev.id !== next.id || prev.type !== next.type) {
        same = false
        break
      }
    }
  }
  const value = same ? previous : sorted.map((node) => ({ id: node.id, type: node.type }))
  outlineMemo = { nodes, value }
  return value
}

export function selectNodeById(state: CanvasStoreState, nodeId: string): CanvasNode | undefined {
  return state.document.nodes[nodeId]
}

export function selectSelectedNode(state: CanvasStoreState): CanvasNode | undefined {
  const [first] = state.selection
  return first === undefined ? undefined : state.document.nodes[first]
}

/** 展示值 = 本地草稿优先，否则服务端字段值。 */
export function selectFieldValue(
  state: CanvasStoreState,
  nodeId: string,
  path: string,
): FieldValue | undefined {
  const draft = state.drafts[`${nodeId}:${path}`]
  if (draft) return draft.value
  const node = state.document.nodes[nodeId]
  if (!node) return undefined
  if (path in node.fields) return node.fields[path]
  if (path in node.settings) return node.settings[path]
  return undefined
}

export function selectHasDraft(state: CanvasStoreState, nodeId: string, path: string): boolean {
  return state.drafts[`${nodeId}:${path}`] !== undefined
}

export function selectServerChangedWhileDirty(
  state: CanvasStoreState,
  nodeId: string,
  path: string,
): boolean {
  return state.serverChangedWhileDirty[`${nodeId}:${path}`] === true
}

let dirtyKeysMemo: RefMemo<string[]> | null = null

/** 草稿 key 列表：`drafts` 未变时返回同一数组引用（不是每次 `Object.keys` 新建）。 */
export function selectDirtyKeys(state: CanvasStoreState): string[] {
  const drafts = state.drafts
  const memo = memoByRefs(dirtyKeysMemo, [drafts], () => Object.keys(drafts))
  dirtyKeysMemo = memo
  return memo.value
}

export type SaveState = 'local' | 'syncing' | 'error' | 'server'

/** "本地已存"与"服务端已存"必须分开显示。 */
export function selectSaveState(state: CanvasStoreState): SaveState {
  const drafts = Object.values(state.drafts)
  if (drafts.some((draft) => draft.committedOpId === undefined)) return 'local'
  if (Object.keys(state.pending).length > 0) return 'syncing'
  if (state.status === 'error') return 'error'
  if (drafts.length > 0) return 'syncing'
  return 'server'
}

export type DisplayEdge = {
  id: string
  from: string
  to: string
  labels: string[]
  source: 'derived'
}

let edgesMemo: { nodes: Record<string, CanvasNode>; value: DisplayEdge[] } | null = null

/**
 * 边是节点槽位的纯投影（04 §2）：目标节点 N 的槽位 S 源为节点 M → 边 M→N；
 * asset / literal / empty 不投影。同 `(from, to)` 合并标签。
 * 边不可选中、不可删除；槽位投影未变（仅其他字段变化）时复用上一个数组引用。
 */
export function selectEdges(state: CanvasStoreState): DisplayEdge[] {
  const nodes = state.document.nodes
  const previous = edgesMemo?.value ?? []
  if (edgesMemo && edgesMemo.nodes === nodes) return previous

  const computed: DisplayEdge[] = []
  const byPair = new Map<string, string[]>()
  for (const target of Object.values(nodes)) {
    for (const slot of Object.values(target.slots)) {
      if (slot.source.type !== 'node') continue
      const from = slot.source.nodeId
      if (from === '') continue
      const key = `${from}->${target.id}`
      const labels = byPair.get(key) ?? []
      if (slot.label !== '') labels.push(slot.label)
      byPair.set(key, labels)
    }
  }
  for (const [key, labels] of byPair) {
    const [from, to] = key.split('->') as [string, string]
    computed.push({ id: `d:${key}`, from, to, labels, source: 'derived' as const })
  }

  let same = previous.length === computed.length
  if (same) {
    for (let i = 0; i < computed.length; i += 1) {
      const prev = previous[i]!
      const next = computed[i]!
      if (prev.id !== next.id || prev.from !== next.from || prev.to !== next.to) {
        same = false
        break
      }
      if (prev.labels.length !== next.labels.length || prev.labels.some((label, j) => next.labels[j] !== label)) {
        same = false
        break
      }
    }
  }
  const value = same ? previous : computed
  edgesMemo = { nodes, value }
  return value
}

let modelRefsMemo: RefMemo<string[]> | null = null

/**
 * 当前画布里各节点引用到的模型清单（去重排序；只跟 document.nodes 引用走）。
 * 供模型能力拉取 hook 订阅：空数组在同一 nodes 引用下保持同一引用，不触发重渲染循环。
 */
export function selectModelRefs(state: CanvasStoreState): string[] {
  const nodes = state.document.nodes
  const memo = memoByRefs(modelRefsMemo, [nodes], () => {
    const refs = new Set<string>()
    for (const node of Object.values(nodes)) {
      const ref = modelRefOfNode(node)
      if (ref) refs.add(ref)
    }
    return [...refs].sort()
  })
  modelRefsMemo = memo
  return memo.value
}

export function selectNodeCount(state: CanvasStoreState): number {
  return Object.keys(state.document.nodes).length
}

let scopeChildCountMemo: RefMemo<Map<string, number>> | null = null

/**
 * 容器子节点数：从**字段行**读 `node.fields['scopeId'] === 容器 id`。
 * 不要用 `CanvasNode.scopeId`——它来自 wire，当前恒为 null。
 * `document.nodes` 引用不变时复用同一张计数表。
 */
export function selectScopeChildCount(state: CanvasStoreState, nodeId: string): number {
  const nodes = state.document.nodes
  const memo = memoByRefs(scopeChildCountMemo, [nodes], () => {
    const counts = new Map<string, number>()
    for (const node of Object.values(nodes)) {
      const parent = node.fields['scopeId']
      if (typeof parent === 'string' && parent !== '') {
        counts.set(parent, (counts.get(parent) ?? 0) + 1)
      }
    }
    return counts
  })
  scopeChildCountMemo = memo
  return memo.value.get(nodeId) ?? 0
}