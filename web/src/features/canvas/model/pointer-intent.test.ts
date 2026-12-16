import { describe, expect, test } from 'bun:test'
import { resolvePointerIntent, type PointerIntentInput } from './pointer-intent'

const base: PointerIntentInput = {
  button: 0,
  pointerType: 'mouse',
  background: true,
  boxSelectEnabled: true,
  spacePressed: false,
  altKey: false,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
}

function withInput(patch: Partial<PointerIntentInput>): PointerIntentInput {
  return { ...base, ...patch }
}

describe('画布指针意图分流（对齐老项目 resolveCanvasPointerIntent）', () => {
  test('select 工具：无修饰空白左键 = select（老默认 canvasTool=box-select）', () => {
    expect(resolvePointerIntent(base)).toBe('select')
  })

  test('hand 工具：无修饰空白左键 = pan', () => {
    expect(resolvePointerIntent(withInput({ boxSelectEnabled: false }))).toBe('pan')
  })

  test('hand 工具：按修饰键仍 = select', () => {
    for (const key of ['altKey', 'ctrlKey', 'metaKey', 'shiftKey'] as const) {
      expect(resolvePointerIntent(withInput({ boxSelectEnabled: false, [key]: true }))).toBe('select')
    }
  })

  test('空格按住 = pan（优先于工具与修饰键）', () => {
    expect(resolvePointerIntent(withInput({ spacePressed: true }))).toBe('pan')
    expect(resolvePointerIntent(withInput({ spacePressed: true, shiftKey: true }))).toBe('pan')
  })

  test('中键 = pan；非左键 = ignore', () => {
    expect(resolvePointerIntent(withInput({ button: 1 }))).toBe('pan')
    expect(resolvePointerIntent(withInput({ button: 2 }))).toBe('ignore')
  })

  test('touch：背景 pan、节点 ignore', () => {
    expect(resolvePointerIntent(withInput({ pointerType: 'touch', background: true }))).toBe('pan')
    expect(resolvePointerIntent(withInput({ pointerType: 'touch', background: false }))).toBe('ignore')
  })

  test('命中节点（非背景）= ignore，交给节点自己处理', () => {
    expect(resolvePointerIntent(withInput({ background: false }))).toBe('ignore')
    expect(resolvePointerIntent(withInput({ background: false, shiftKey: true }))).toBe('ignore')
  })
})
