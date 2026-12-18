import { beforeEach, describe, expect, test } from 'bun:test'
import { applyChangeOps, withReceiptRevision, type CanvasDocument } from './document'
import { selectEdges, selectNodeOutline } from './selectors'
import { useCanvasStore } from './store'
import type { CanvasNode, Cursor } from './types'

function node(id: string, content: string, x = 0): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x, y: 0, width: 100, height: 50, content },
    settings: {},
    runtime: {},
    slots: {},
  }
}

function docFor(nodes: CanvasNode[], revision = 1): CanvasDocument {
  return { canvasId: 'c1', revision, nodes: Object.fromEntries(nodes.map((item) => [item.id, item])) }
}

beforeEach(() => {
  useCanvasStore.getState().resetSession('c1')
})

describe('更新粒度：文档安装的结构共享', () => {
  test('node.upsert 只替换目标节点引用，兄弟节点保持同一对象', () => {
    const document = docFor([node('a', 'old'), node('b', 'keep')])
    const result = applyChangeOps(document, [
      { type: 'node.upsert', nodeId: 'a', fields: { content: 'new' } },
    ])
    expect(result.failures).toEqual([])
    expect(result.document).not.toBe(document)
    expect(result.document.nodes['a']).not.toBe(document.nodes['a'])
    expect(result.document.nodes['a']!.fields['content']).toBe('new')
    expect(result.document.nodes['b']).toBe(document.nodes['b'])
  })

  test('node.notice 不命中任何节点时返回原文档引用', () => {
    const document = docFor([node('a', 'x')])
    const result = applyChangeOps(document, [{ type: 'node.notice', nodeId: 'a', notice: 'ok' }])
    expect(result.document).toBe(document)
  })

  test('withReceiptRevision 在 revision 未推进时返回原文档引用', () => {
    const document = docFor([node('a', 'x')], 5)
    expect(
      withReceiptRevision(document, {
        revision: 5,
        changes: [],
        conflicts: [],
      }),
    ).toBe(document)
  })
})

describe('更新粒度：会话安装保留无关切片引用', () => {
  test('后端事件只改 n1 时，n2 / selection / viewEdges / drafts 引用不变', () => {
    const n1 = node('n1', 'old', 0)
    const n2 = node('n2', 'keep', 400)
    const document = docFor([n1, n2], 2)
    const viewEdges = [{ from: 'n1', to: 'n2', labels: [] }]
    const drafts = {}
    useCanvasStore.setState({
      document,
      lastRevision: 2,
      cursor: 'c2' as unknown as Cursor,
      selection: ['n1', 'n2'],
      viewEdges,
      visualEdges: [],
      drafts,
      serverChangedWhileDirty: {},
      pending: {},
      conflicts: [],
      status: 'live',
      error: null,
    })
    const before = useCanvasStore.getState()

    before.installChanges({
      cursor: 'c3' as unknown as Cursor,
      revision: 3,
      final: false,
      surface: 'user',
      ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'remote' } }],
    })

    const after = useCanvasStore.getState()
    expect(after.document.nodes['n1']).not.toBe(before.document.nodes['n1'])
    expect(after.document.nodes['n1']!.fields['content']).toBe('remote')
    expect(after.document.nodes['n2']).toBe(before.document.nodes['n2'])
    expect(after.selection).toBe(before.selection)
    expect(after.viewEdges).toBe(before.viewEdges)
    expect(after.drafts).toBe(before.drafts)
    expect(selectEdges(after)).toBe(selectEdges(before))
  })
})

describe('更新粒度：派生选择器只在可见信息变化时换引用', () => {
  test('selectNodeOutline：内容字段编辑复用同一摘要数组，节点增删才换', () => {
    const document = docFor([node('a', 'one'), node('b', 'two')])
    useCanvasStore.setState({ document })
    const state1 = useCanvasStore.getState()
    const outline1 = selectNodeOutline(state1)

    useCanvasStore.setState({
      document: applyChangeOps(document, [
        { type: 'node.upsert', nodeId: 'a', fields: { content: 'edited' } },
      ]).document,
    })
    const outline2 = selectNodeOutline(useCanvasStore.getState())
    expect(outline2).toBe(outline1)

    useCanvasStore.setState({
      document: applyChangeOps(useCanvasStore.getState().document, [
        { type: 'node.upsert', nodeId: 'c', nodeType: 'text', fields: { x: 10, y: 20 } },
      ]).document,
    })
    const outline3 = selectNodeOutline(useCanvasStore.getState())
    expect(outline3).not.toBe(outline1)
    expect(outline3.map((item) => item.id).sort()).toEqual(['a', 'b', 'c'])
  })
})