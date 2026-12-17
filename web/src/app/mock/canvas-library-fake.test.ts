import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { CanvasTransport } from '@/features/canvas'
import { createFakeCanvasLibraryPorts } from './canvas-library-fake'

const win = new Window({ url: 'http://localhost/?lang=en-US' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.localStorage = win.localStorage

/** 桩 transport：按 id 返回固定节点数，记录被读取的画布 id。 */
function stubTransport(nodeCountById: Record<string, number>, fallback = 0): {
  transport: CanvasTransport
  readIds: string[]
} {
  const readIds: string[] = []
  const transport = {
    async read(canvasId: string) {
      readIds.push(canvasId)
      const count = nodeCountById[canvasId] ?? fallback
      return {
        canvasId,
        revision: 0,
        nodes: Array.from({ length: count }, (_, index) => ({ id: `n_${index}`, type: 'text' })),
        edges: [],
      }
    },
  } as unknown as CanvasTransport
  return { transport, readIds }
}

describe('canvas library fake ports', () => {
  test('空存储回退种子：list 返回 demo-canvas，nodeCount 来自 transport.read', async () => {
    win.localStorage.clear()
    const { transport } = stubTransport({ 'demo-canvas': 2 })
    const ports = createFakeCanvasLibraryPorts(transport, 'account-seed')
    const summaries = await ports.read.list()
    expect(summaries).toHaveLength(1)
    expect(summaries[0]).toMatchObject({ id: 'demo-canvas', title: 'Demo Canvas', nodeCount: 2 })
  })

  test('create → list 可见新条目；rename / remove 生效', async () => {
    win.localStorage.clear()
    const { transport } = stubTransport({ 'demo-canvas': 1 }, 3)
    const ports = createFakeCanvasLibraryPorts(transport, 'account-write')

    const created = await ports.command.create('  Second Canvas  ')
    expect(created.ok).toBe(true)
    if (!created.ok) return
    const canvasId = created.canvasId

    let summaries = await ports.read.list()
    expect(summaries.map((entry) => entry.title)).toContain('Second Canvas')
    const createdEntry = summaries.find((entry) => entry.id === canvasId)
    expect(createdEntry?.nodeCount).toBe(3)

    const renamed = await ports.command.rename(canvasId, 'Renamed Canvas')
    expect(renamed.ok).toBe(true)
    summaries = await ports.read.list()
    expect(summaries.find((entry) => entry.id === canvasId)?.title).toBe('Renamed Canvas')

    const removed = await ports.command.remove(canvasId)
    expect(removed.ok).toBe(true)
    summaries = await ports.read.list()
    expect(summaries.some((entry) => entry.id === canvasId)).toBe(false)
  })

  test('找不到条目返回 not_found；空标题返回 invalid', async () => {
    win.localStorage.clear()
    const { transport } = stubTransport({})
    const ports = createFakeCanvasLibraryPorts(transport, 'account-fail')

    expect(await ports.command.remove('missing')).toMatchObject({ ok: false, reason: 'not_found' })
    expect(await ports.command.rename('missing', 'New Title')).toMatchObject({
      ok: false,
      reason: 'not_found',
    })
    expect(await ports.command.create('   ')).toMatchObject({ ok: false, reason: 'invalid' })
    expect(await ports.command.rename('demo-canvas', '  ')).toMatchObject({
      ok: false,
      reason: 'invalid',
    })
  })

  test('删除 demo 后不再重新种子（存储为空数组）', async () => {
    win.localStorage.clear()
    const { transport } = stubTransport({})
    const ports = createFakeCanvasLibraryPorts(transport, 'account-no-reseed')
    await ports.command.remove('demo-canvas')
    expect(await ports.read.list()).toHaveLength(0)
  })
})
