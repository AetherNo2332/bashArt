import type { WorldRect } from './geometry'
import { nodeIdsIntersect, nodeIdsWithin } from './geometry'
import type { CanvasNode } from './types'

/**
 * 框选决策纯函数：修饰键 → 策略、拖动方向 → 命中模式、初始选区 + 命中集 → 最终选区。
 *
 * 行为口径对齐老项目 canvas-selection.ts：
 * - 策略在 pointerdown 按下瞬间锁定（不受松手时修饰键变化影响）；
 * - 命中模式只看 X 拖动方向，向右含原地 = contain，向左 = intersect；
 * - 四种策略一次性算出**最终**选区，而不是交给装配层做增量 patch。
 *
 * 本文件不依赖 React / DOM；hook 只负责状态机与 window 监听。
 */

export type SelectionStrategy = 'replace' | 'add' | 'subtract' | 'toggle'

export type SelectionHitMode = 'contain' | 'intersect'

export interface SelectionModifiers {
  altKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
}

/** alt→subtract；ctrl/meta→toggle；shift→add；无→replace。 */
export function resolveSelectionStrategy(modifiers: SelectionModifiers): SelectionStrategy {
  if (modifiers.altKey) return 'subtract'
  if (modifiers.ctrlKey || modifiers.metaKey) return 'toggle'
  if (modifiers.shiftKey) return 'add'
  return 'replace'
}

/** 只看 X：curX >= startX 为 contain，否则 intersect（原地视为 contain）。 */
export function resolveHitMode(startWorldX: number, currentWorldX: number): SelectionHitMode {
  return currentWorldX >= startWorldX ? 'contain' : 'intersect'
}

/** 规范化矩形已丢方向，命中模式由调用方显式传入。 */
export function nodeIdsHit(
  nodes: readonly CanvasNode[],
  rect: WorldRect,
  hitMode: SelectionHitMode,
): string[] {
  return hitMode === 'contain' ? nodeIdsWithin(nodes, rect) : nodeIdsIntersect(nodes, rect)
}

/**
 * 初始选区 + 命中集 → 最终选区（一次性算清，不改入参）。
 * - replace：最终 = 命中集
 * - add：初始 ∪ 命中
 * - subtract：初始 − 命中
 * - toggle：命中项在初始中则删、否则加
 */
export function applySelectionStrategy(
  initialSelection: Iterable<string>,
  hitNodeIds: Iterable<string>,
  strategy: SelectionStrategy,
): string[] {
  const hits = Array.from(hitNodeIds)
  if (strategy === 'replace') return Array.from(new Set(hits))
  const next = new Set(initialSelection)
  for (const id of hits) {
    if (strategy === 'add') next.add(id)
    else if (strategy === 'subtract') next.delete(id)
    else if (next.has(id)) next.delete(id)
    else next.add(id)
  }
  return Array.from(next)
}

/**
 * 空白单击（未越过阈值）：只有 replace 清空；其余策略原样回传初始选区快照。
 * 返回可直接交给 onSelect 的 [ids, mode]。
 */
export function resolveBlankClickSelection(
  initialSelection: Iterable<string>,
  strategy: SelectionStrategy,
): { ids: string[]; mode: SelectionStrategy } {
  return {
    ids: strategy === 'replace' ? [] : Array.from(initialSelection),
    mode: strategy,
  }
}
