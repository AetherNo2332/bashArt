import { describe, expect, test } from 'bun:test'
import { createFakeCanvasTransport } from './canvas-fake'
import { toCursor, type Command } from '@/features/canvas'

function command(overrides: Partial<Command>): Command {
  return {
    surface: 'user',
    opId: 'op-1',
    baseRevision: 0,
    creates: [],
    deletes: [],
    fieldWrites: [],
    slots: [],
    ...overrides,
  }
}

const createCmd = (opId: string) =>
  command({ opId, creates: [{ type: 'text', scopeId: null, fields: { content: '' } }] })

const writeCmd = (opId: string, nodeId: string, value: string, baseVersion: number) =>
  command({
    opId,
    fieldWrites: [{ nodeId, path: 'content', op: 'set', value, baseVersion }],
  })

describe('开发 fake 与真实适配层同形', () => {
  test('节点 id 不可复用：两次创建不同，且不是自增序号', async () => {
    const transport = createFakeCanvasTransport()
    const first = await transport.apply('c1', createCmd('op-1'))
    const second = await transport.apply('c1', createCmd('op-2'))
    const id1 = first.changes[0]?.nodeId ?? ''
    const id2 = second.changes[0]?.nodeId ?? ''
    expect(id1).not.toBe(id2)
    expect(id1).toMatch(/^n_[0-9a-f]{32}$/)
    expect(id2).toMatch(/^n_[0-9a-f]{32}$/)
    expect(id1).not.toBe('n_1')
  })

  test('跨画布重建 id 不命中：新 transport 不会重现旧 id', async () => {
    const old = await createFakeCanvasTransport().apply('c1', createCmd('op-1'))
    const oldId = old.changes[0]?.nodeId ?? ''
    const fresh = await createFakeCanvasTransport().apply('c1', createCmd('op-1'))
    expect(fresh.changes[0]?.nodeId).not.toBe(oldId)
  })

  test('建节点 → 事件带 revision → 读回节点表', async () => {
    const transport = createFakeCanvasTransport()
    const receipt = await transport.apply('c1', createCmd('op-1'))
    expect(receipt.revision).toBe(1)
    expect(receipt.changes[0]?.type).toBe('node.upsert')
    const view = await transport.read('c1')
    expect(view.nodes).toHaveLength(1)
    expect(view.nodes[0]?.fields['content']).toBe('')
  })

  test('同 opId 同体重放：返回原回执且不发新事件', async () => {
    const transport = createFakeCanvasTransport()
    const first = await transport.apply('c1', createCmd('op-1'))
    const second = await transport.apply('c1', createCmd('op-1'))
    expect(second.revision).toBe(first.revision)
    expect(second.changes).toEqual(first.changes)
    expect((await transport.head('c1')).revision).toBe(1)
    expect((await transport.read('c1')).nodes).toHaveLength(1)
  })

  test('同 opId 不同体：拒绝 operation_id_reused', async () => {
    const transport = createFakeCanvasTransport()
    await transport.apply('c1', createCmd('op-1'))
    await expect(
      transport.apply('c1', command({ opId: 'op-1', creates: [{ type: 'text', scopeId: null, fields: {} }] })),
    ).rejects.toMatchObject({ reason: 'operation_id_reused' })
  })

  test('同字段 LWW：旧 baseVersion 覆盖仍生效，但回执标注 superseded', async () => {
    const transport = createFakeCanvasTransport()
    await transport.apply('c1', createCmd('op-1'))
    const nodeId = (await transport.read('c1')).nodes[0]!.id
    await transport.apply('c1', writeCmd('op-2', nodeId, 'first', 1))
    const stale = await transport.apply('c1', writeCmd('op-3', nodeId, 'second', 1))
    expect(stale.conflicts[0]).toMatchObject({
      type: 'superseded',
      path: 'content',
      serverVersion: 2,
      clientBaseVersion: 1,
    })
    expect((await transport.read('c1')).nodes[0]?.fields['content']).toBe('second')
  })

  test('写已删节点：entity_deleted；写运行域字段：invalid_command', async () => {
    const transport = createFakeCanvasTransport()
    await transport.apply('c1', createCmd('op-1'))
    const nodeId = (await transport.read('c1')).nodes[0]!.id
    await transport.apply('c1', command({ opId: 'op-2', deletes: [nodeId] }))
    await expect(transport.apply('c1', writeCmd('op-3', nodeId, 'x', 1))).rejects.toMatchObject({
      reason: 'entity_deleted',
    })

    const live = await transport.apply('c1', createCmd('op-4'))
    const liveId = live.changes[0]?.nodeId ?? ''
    await expect(
      transport.apply(
        'c1',
        command({
          opId: 'op-5',
          fieldWrites: [{ nodeId: liveId, path: 'status', op: 'set', value: 'running' }],
        }),
      ),
    ).rejects.toMatchObject({ reason: 'invalid_command' })
  })

  test('订阅是安装权威：apply 后事件从 changes 流出', async () => {
    const transport = createFakeCanvasTransport()
    const ac = new AbortController()
    const iterator = transport.changes('c1', null, ac.signal)[Symbol.asyncIterator]()
    const pending = iterator.next()
    const receipt = await transport.apply('c1', createCmd('op-1'))
    const { value, done } = await pending
    expect(done).toBe(false)
    expect(value?.revision).toBe(receipt.revision)
    expect(value?.final).toBe(true)
    ac.abort()
    await iterator.return?.()
  })

  test('订阅按游标续传，不从头重放', async () => {
    const transport = createFakeCanvasTransport()
    const first = await transport.apply('c1', createCmd('op-1'))
    const second = await transport.apply('c1', createCmd('op-2'))
    const ac = new AbortController()
    const iterator = transport.changes('c1', toCursor(`r${first.revision}`), ac.signal)[
      Symbol.asyncIterator
    ]()
    const { value } = await iterator.next()
    expect(value?.revision).toBe(second.revision)
    ac.abort()
    await iterator.return?.()
  })
})