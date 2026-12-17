import { beforeEach, describe, expect, test } from 'bun:test'
import { selectDirtyKeys, selectEdges, selectNodeList, selectSaveState, selectScopeChildCount } from './selectors'
import { useCanvasStore } from './store'
import type { CanvasView } from './types'

/**
 * 回归：zustand v5 的 selector 走 useSyncExternalStore，
 * 同一状态必须返回同一引用；返回新数组即"快照永远变了"→ 无限重渲染。
 * 修复前 `selectDirtyKeys` / `selectEdges` 每次都新建，本文件会红。
 */

const view: CanvasView = {
  canvasId: 'c1',
  revision: 1,
  nodes: [
    {
      id: 'n1',
      type: 'text',
      rawType: 'text',
      scopeId: null,
      version: 1,
      fields: { content: 'a', x: 10, y: 10 },
      settings: {},
      runtime: {},
      slots: {},
    },
    {
      id: 'n2',
      type: 'image',
      rawType: 'image',
      scopeId: null,
      version: 1,
      fields: {
        references: {
          'slot-0': { kind: 'text', label: '源文本', role: '', source: { type: 'node', nodeId: 'n1' } },
        },
      },
      settings: {},
      runtime: {},
      slots: {},
    },
  ],
}

const state = () => useCanvasStore.getState()

beforeEach(() => {
  state().resetSession('c1')
  state().installSnapshot(view)
  state().setDraft({ nodeId: 'n1', path: 'content', value: 'typing', baseRevision: 1 })
})

describe('selector 引用稳定性（无限重渲染回归）', () => {
  test('状态未变：数组型 selector 返回同一引用', () => {
    expect(selectNodeList(state())).toBe(selectNodeList(state()))
    expect(selectDirtyKeys(state())).toBe(selectDirtyKeys(state()))
    expect(selectEdges(state())).toBe(selectEdges(state()))
  })

  test('派生边的元素对象也不每次新建', () => {
    const [firstEdge] = selectEdges(state())
    const [secondEdge] = selectEdges(state())
    expect(secondEdge).toBe(firstEdge)
  })

  test('标量 selector 不产生新对象（本来就稳定）', () => {
    expect(selectSaveState(state())).toBe(selectSaveState(state()))
  })

  test('真源变化时确实重算，且内容正确', () => {
    const beforeNodes = selectNodeList(state())
    const beforeDirty = selectDirtyKeys(state())

    state().clearDraft('n1', 'content')
    const clearedDirty = selectDirtyKeys(state())
    expect(clearedDirty).not.toBe(beforeDirty)
    expect(clearedDirty).toEqual([])

    state().installSnapshot({
      ...view,
      revision: 2,
      nodes: [...view.nodes, { ...view.nodes[0]!, id: 'n3', fields: { x: 0, y: 0 } }],
    })
    const afterNodes = selectNodeList(state())
    expect(afterNodes).not.toBe(beforeNodes)
    expect(afterNodes.map((node) => node.id)).toEqual(['n2', 'n3', 'n1'])

    state().installSnapshot({ ...view, revision: 3, nodes: [] })
    expect(selectEdges(state())).toEqual([])
  })

  test('边从目标节点槽位纯投影：node 源出边，asset/literal 不投影', () => {
    expect(selectEdges(state())).toEqual([
      { id: 'd:n1->n2', from: 'n1', to: 'n2', labels: ['源文本'], source: 'derived' },
    ])
  })
})

describe('selectScopeChildCount', () => {
  test('按 fields.scopeId 统计子节点：0 与多子节点', () => {
    state().installSnapshot({
      canvasId: 'c1',
      revision: 1,
      nodes: [
        { id: 'f1', type: 'frame', rawType: 'frame', scopeId: null, version: 1, fields: {}, settings: {}, runtime: {}, slots: {} },
        { id: 'c1', type: 'text', rawType: 'text', scopeId: null, version: 1, fields: { scopeId: 'f1' }, settings: {}, runtime: {}, slots: {} },
        { id: 'c2', type: 'text', rawType: 'text', scopeId: null, version: 1, fields: { scopeId: 'f1' }, settings: {}, runtime: {}, slots: {} },
        { id: 'c3', type: 'text', rawType: 'text', scopeId: null, version: 1, fields: { scopeId: 'other' }, settings: {}, runtime: {}, slots: {} },
      ],
    })
    expect(selectScopeChildCount(state(), 'f1')).toBe(2)
    expect(selectScopeChildCount(state(), 'missing')).toBe(0)
  })
})