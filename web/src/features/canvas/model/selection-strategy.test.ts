import { describe, expect, test } from 'bun:test'
import type { CanvasNode } from './types'
import type { WorldRect } from './geometry'
import {
  applySelectionStrategy,
  nodeIdsHit,
  resolveBlankClickSelection,
  resolveHitMode,
  resolveSelectionStrategy,
  type SelectionModifiers,
} from './selection-strategy'

const none: SelectionModifiers = {
  altKey: false, ctrlKey: false, metaKey: false, shiftKey: false,
}
const mod = (patch: Partial<SelectionModifiers>): SelectionModifiers => ({ ...none, ...patch })

function node(id: string, x: number, y: number, width: number, height: number): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x, y, width, height },
    settings: {},
    runtime: {},
    slots: {},
  }
}

describe('修饰键 → 策略（老 resolveCanvasSelectionStrategy 口径）', () => {
  test('alt 优先，其次 ctrl/meta → toggle，再 shift → add，无 → replace', () => {
    expect(resolveSelectionStrategy(none)).toBe('replace')
    expect(resolveSelectionStrategy(mod({ shiftKey: true }))).toBe('add')
    expect(resolveSelectionStrategy(mod({ ctrlKey: true }))).toBe('toggle')
    expect(resolveSelectionStrategy(mod({ metaKey: true }))).toBe('toggle')
    expect(resolveSelectionStrategy(mod({ altKey: true }))).toBe('subtract')
    // alt 同时按下时压过 ctrl/meta/shift
    expect(resolveSelectionStrategy(mod({ altKey: true, shiftKey: true, metaKey: true }))).toBe('subtract')
  })

  test('策略锁定：锁定按下瞬间的策略，松手时改修饰键不影响结果', () => {
    // pointerdown 按下瞬间锁定为 add
    const downStrategy = resolveSelectionStrategy(mod({ shiftKey: true }))
    expect(downStrategy).toBe('add')
    // pointerup 时修饰键已变（alt 按下），若此刻重算会得到 subtract
    const upStrategy = resolveSelectionStrategy(mod({ altKey: true }))
    expect(upStrategy).toBe('subtract')

    const initial = ['a']
    const hits = ['b']
    // 提交路径只用锁定值 → add，结果含 b；若误用松手值则 b 会被减掉
    expect(applySelectionStrategy(initial, hits, downStrategy)).toEqual(['a', 'b'])
    expect(applySelectionStrategy(initial, hits, upStrategy)).toEqual(['a'])
  })
})

describe('拖动方向 → 命中模式（只看 X）', () => {
  test('curX >= startX → contain；curX < startX → intersect；原地算 contain', () => {
    expect(resolveHitMode(100, 180)).toBe('contain')
    expect(resolveHitMode(100, 100)).toBe('contain')
    expect(resolveHitMode(100, 20)).toBe('intersect')
  })

  test('同一矩形：向右拖只认全包节点，向左拖额外认到相交节点', () => {
    const rect: WorldRect = { x: 20, y: 10, width: 60, height: 50 }
    const nodes = [
      node('inside', 30, 20, 10, 10),      // 完全在内
      node('overlap', 70, 50, 20, 20),     // 与框相交但不全包
      node('far', 200, 200, 10, 10),       // 框外
    ]
    expect(nodeIdsHit(nodes, rect, 'contain')).toEqual(['inside'])
    expect(nodeIdsHit(nodes, rect, 'intersect')).toEqual(['inside', 'overlap'])
  })
})

describe('初始选区 + 命中集 → 最终选区（四种策略一次算清）', () => {
  const initial = ['a', 'b', 'c']
  const hits = ['b', 'd']

  test('replace：最终 = 命中集', () => {
    expect(applySelectionStrategy(initial, hits, 'replace')).toEqual(['b', 'd'])
    expect(applySelectionStrategy(initial, [], 'replace')).toEqual([])
  })

  test('add：初始 ∪ 命中', () => {
    expect(applySelectionStrategy(initial, hits, 'add')).toEqual(['a', 'b', 'c', 'd'])
  })

  test('subtract：初始 − 命中', () => {
    expect(applySelectionStrategy(initial, hits, 'subtract')).toEqual(['a', 'c'])
  })

  test('toggle：命中项在初始则删、否则加', () => {
    expect(applySelectionStrategy(initial, hits, 'toggle')).toEqual(['a', 'c', 'd'])
    expect(applySelectionStrategy(initial, ['a'], 'toggle')).toEqual(['b', 'c'])
  })

  test('非 replace 的空命中保持初始选区；重复 id 不产生重复项', () => {
    expect(applySelectionStrategy(initial, [], 'add')).toEqual(initial)
    expect(applySelectionStrategy(initial, [], 'subtract')).toEqual(initial)
    expect(applySelectionStrategy(initial, [], 'toggle')).toEqual(initial)
    expect(applySelectionStrategy(['a'], ['a', 'a'], 'replace')).toEqual(['a'])
    expect(applySelectionStrategy(['a'], ['b', 'b'], 'add')).toEqual(['a', 'b'])
  })
})

describe('空白单击（未越过阈值）', () => {
  test('只有 replace 清空；add/subtract/toggle 回传初始快照', () => {
    const initial = ['a', 'b']
    expect(resolveBlankClickSelection(initial, 'replace')).toEqual({ ids: [], mode: 'replace' })
    expect(resolveBlankClickSelection(initial, 'add')).toEqual({ ids: initial, mode: 'add' })
    expect(resolveBlankClickSelection(initial, 'subtract')).toEqual({ ids: initial, mode: 'subtract' })
    expect(resolveBlankClickSelection(initial, 'toggle')).toEqual({ ids: initial, mode: 'toggle' })
  })

  test('返回的 ids 是新数组，不复用初始引用', () => {
    const initial = ['a']
    const result = resolveBlankClickSelection(initial, 'add')
    expect(result.ids).not.toBe(initial)
  })
})
