import { describe, expect, test } from 'bun:test'
import {
  addToSelection,
  isSelected,
  removeFromSelection,
  selectRange,
  toggleInSelection,
} from './selection'

describe('选中集合', () => {
  test('toggle：未选中追加，已选中移除，不产生重复', () => {
    expect(toggleInSelection([], 'a')).toEqual(['a'])
    expect(toggleInSelection(['a'], 'a')).toEqual([])
    expect(toggleInSelection(['a', 'b'], 'c')).toEqual(['a', 'b', 'c'])
  })

  test('追加去重；移除只删命中项', () => {
    expect(addToSelection(['a'], ['a', 'b', 'b'])).toEqual(['a', 'b'])
    expect(removeFromSelection(['a', 'b', 'c'], ['b', 'x'])).toEqual(['a', 'c'])
    expect(isSelected(['a', 'b'], 'b')).toBe(true)
    expect(isSelected(['a', 'b'], 'c')).toBe(false)
  })
})

describe('Shift 连选区间', () => {
  const visible = ['a', 'b', 'c', 'd', 'e']

  test('向后连选：锚点到当前项区间并入选区', () => {
    expect(selectRange(visible, 'a', 'c', [])).toEqual(['a', 'b', 'c'])
  })

  test('向前连选：区间上下界交换后仍覆盖完整范围', () => {
    expect(selectRange(visible, 'e', 'b', [])).toEqual(['b', 'c', 'd', 'e'])
  })

  test('与现有选区取并集，不剔除已选项', () => {
    expect(selectRange(visible, 'a', 'c', ['e'])).toEqual(['e', 'a', 'b', 'c'])
  })

  test('锚点不在可见列表时退化为只选当前项', () => {
    expect(selectRange(visible, 'missing', 'c', [])).toEqual(['c'])
    expect(selectRange(visible, 'a', 'missing', [])).toEqual(['missing'])
  })
})
