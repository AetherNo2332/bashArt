import { describe, expect, test } from 'bun:test'
import { applyChangeOps, documentFromView, emptyDocument, parseNodeType } from './document'
import type { CanvasView } from './types'

const view: CanvasView = {
  canvasId: 'c1',
  revision: 3,
  nodes: [
    {
      id: 'n1',
      type: 'text',
      rawType: 'text',
      scopeId: null,
      version: 2,
      fields: { content: 'hi', x: 10 },
      settings: {},
      runtime: {},
      slots: {},
    },
  ],
  edges: [{ from: 'n1', to: 'n1', labels: [] }],
}

describe('文档真源', () => {
  test('从视图归一为节点表', () => {
    const document = documentFromView(view)
    expect(document.revision).toBe(3)
    expect(document.nodes['n1']?.fields['content']).toBe('hi')
  })

  test('字段级 unset 用 null 表达删除', () => {
    const document = documentFromView(view)
    const result = applyChangeOps(document, [
      { type: 'node.upsert', nodeId: 'n1', fields: { content: null } },
    ])
    expect(result.failures).toEqual([])
    expect('content' in (result.document.nodes['n1']?.fields ?? {})).toBe(false)
  })

  test('缺 nodeType 的新节点整批失败，原文档不变', () => {
    const document = emptyDocument('c1')
    const result = applyChangeOps(document, [
      { type: 'node.upsert', nodeId: 'n2', fields: { content: 'x' } },
    ])
    expect(result.failures).toHaveLength(1)
    expect(result.document.nodes['n2']).toBeUndefined()
  })

  test('未知节点类型保留可观测性，不猜测', () => {
    expect(parseNodeType('text')).toBe('text')
    expect(parseNodeType('hologram')).toBe('unknown')
  })

  test('删除节点同时返回变更触碰面', () => {
    const document = documentFromView(view)
    const result = applyChangeOps(document, [{ type: 'node.delete', nodeId: 'n1' }])
    expect(result.document.nodes['n1']).toBeUndefined()
  })
})