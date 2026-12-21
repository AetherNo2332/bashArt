import { describe, expect, test } from 'bun:test'
import { emptyDocument } from './document'
import { emptyInstallState, installBatch, installSnapshot } from './install'
import { toCursor, type CanvasNode, type CanvasView, type ChangeBatch } from './types'

function node(overrides: Partial<CanvasNode> = {}): CanvasNode {
  return {
    id: 'n1',
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { content: 'server' },
    settings: {},
    runtime: {},
    slots: {},
    ...overrides,
  }
}

function view(revision = 1, nodes: CanvasNode[] = [node()]): CanvasView {
  return { canvasId: 'c1', revision, nodes }
}

function batch(overrides: Partial<ChangeBatch> = {}): ChangeBatch {
  return {
    cursor: toCursor('r2'),
    revision: 2,
    final: true,
    surface: 'user',
    ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'remote' } }],
    ...overrides,
  }
}

describe('订阅安装（消费侧不变量）', () => {
  test('快照安装建立水位', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(7))
    expect(state.lastRevision).toBe(7)
    expect(state.document.nodes['n1']?.fields['content']).toBe('server')
  })

  test('③ 旧 revision 批次丢弃（不重复安装）', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(5))
    const outcome = installBatch(state, batch({ revision: 5 }))
    expect(outcome.kind).toBe('ignored')
  })

  test('⑦ 同字段按 revision 单调安装，后到覆盖先到', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const first = installBatch(
      state,
      batch({ revision: 2, cursor: toCursor('r2'), ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'a' } }] }),
    )
    expect(first.kind).toBe('installed')
    if (first.kind !== 'installed') return
    const second = installBatch(
      first.state,
      batch({ revision: 3, cursor: toCursor('r3'), ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'b' } }] }),
    )
    expect(second.kind).toBe('installed')
    if (second.kind !== 'installed') return
    expect(second.state.document.nodes['n1']?.fields['content']).toBe('b')
    expect(second.state.lastRevision).toBe(3)
    expect(second.state.cursor).toBe(toCursor('r3'))
  })

  test('字段级 unset：null 删除字段行', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(
      state,
      batch({ ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: null } }] }),
    )
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect('content' in (outcome.state.document.nodes['n1']?.fields ?? {})).toBe(false)
  })

  test('② 命中本地草稿的字段进 deferred，但真源仍是服务端值', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(state, batch(), new Set(['n1:content']))
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect(outcome.deferred).toEqual(['n1:content'])
    expect(outcome.state.document.nodes['n1']?.fields['content']).toBe('remote')
  })

  test('⑥ 无法定序的帧不得推进水位', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(state, batch({ revision: undefined }))
    expect(outcome.kind).toBe('failed')
    expect(state.lastRevision).toBe(1)
    expect(state.cursor).toBeNull()
  })

  test('⑥ 缺少 nodeType 的新节点整批失败，不留部分应用', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(
      state,
      batch({
        ops: [
          { type: 'node.upsert', nodeId: 'n1', fields: { content: 'changed' } },
          { type: 'node.upsert', nodeId: 'n2', fields: { content: 'new' } },
        ],
      }),
    )
    expect(outcome.kind).toBe('failed')
    expect(state.document.nodes['n1']?.fields['content']).toBe('server')
    expect(state.document.nodes['n2']).toBeUndefined()
  })

  test('① 跨画布事件被拒绝', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(state, batch(), new Set(), 'c2')
    expect(outcome.kind).toBe('ignored')
  })

  test('⑤ 通知类事件只记录，不改变字段', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(
      state,
      batch({ ops: [{ type: 'node.notice', notice: 'agent working' }] }),
    )
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect(outcome.state.document.nodes['n1']?.fields['content']).toBe('server')
  })

  test('revision 跳号标记 gapDetected（不静默）', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(state, batch({ revision: 4 }))
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect(outcome.state.gapDetected).toBe(true)
  })

  test('④ 远端新增不被本地数组遮蔽', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const outcome = installBatch(
      state,
      batch({ ops: [{ type: 'node.upsert', nodeId: 'n2', nodeType: 'text', fields: { content: 'new' } }] }),
    )
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect(Object.keys(outcome.state.document.nodes).sort()).toEqual(['n1', 'n2'])
  })

  test('切模型归一 notes 随已安装批次产出；旧 revision 重放不再重复产出', () => {
    const state = installSnapshot(emptyInstallState(emptyDocument('c1')), view(1))
    const notes = [
      { reason: 'capability_reconcile' as const, field: 'ratio', from: '16:9', to: '1:1' },
      { reason: 'missing_required' as const, field: 'resolution', from: '4k' },
    ]
    const outcome = installBatch(
      state,
      batch({
        revision: 2,
        ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { ratio: '1:1' }, notes }],
      }),
    )
    if (outcome.kind !== 'installed') throw new Error(outcome.kind)
    expect(outcome.notes).toEqual(notes.map((note) => ({ nodeId: 'n1', note })))

    const replay = installBatch(outcome.state, batch({ revision: 2 }))
    expect(replay.kind).toBe('ignored')
  })
})