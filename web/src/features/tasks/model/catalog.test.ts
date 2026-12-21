import { describe, expect, test } from 'bun:test'
import { applyCatalogNames, mergeTaskDetail } from './catalog'
import { makeTask } from './fixtures'

describe('目录名称补全', () => {
  test('按 logical_model_id / canvasId 命中目录时替换展示名，不命中保留真实回退值', () => {
    const items = [
      makeTask({ id: 't1', modelId: 'lm-1', modelName: 'mock-image', canvasId: 'c1', canvasName: 'c1' }),
      makeTask({ id: 't2', modelId: 'lm-x', modelName: 'mock-other', canvasId: 'c-x', canvasName: 'c-x' }),
    ]
    const resolved = applyCatalogNames(
      items,
      [
        { id: 'lm-1', name: 'Mock Image' },
        { id: 'lm-2', name: 'Unused' },
      ],
      [{ id: 'c1', name: 'Campaign' }],
    )
    expect(resolved[0]).toMatchObject({ modelName: 'Mock Image', canvasName: 'Campaign' })
    // 目录缺省时保留适配器给出的真实冻结键 / 画布 id，不编造名称。
    expect(resolved[1]).toMatchObject({ modelName: 'mock-other', canvasName: 'c-x' })
    // 原数组不原地改写。
    expect(items[0]?.modelName).toBe('mock-image')
  })

  test('空目录时原样返回，不改变字段', () => {
    const item = makeTask({ id: 't1', modelName: 'mock-image' })
    expect(applyCatalogNames([item], [], [])[0]).toBe(item)
  })
})

describe('列表身份 + 快照合并', () => {
  test('快照为执行 / 计费 / 资源 / actions 权威；快照缺失的冻结提交身份从列表项保留', () => {
    const base = makeTask({
      id: 'task-1',
      title: 'generate',
      capability: 'image',
      operation: 'generate',
      modelId: 'lm-1',
      modelKey: 'mock-image',
      modelName: 'Mock Image',
      canvasId: 'canvas-1',
      canvasName: 'Campaign',
      credits: 12.5,
      createdAt: 1000,
      updatedAt: 2000,
    })
    const detail = makeTask({
      id: 'task-1',
      title: 'canvas_image', // 快照无 operation，派生标题回退 type
      type: 'canvas_image',
      capability: '', // 快照合同无 capability
      operation: null,
      modelId: '',
      modelKey: '',
      modelName: '',
      canvasId: 'canvas-1',
      canvasName: 'canvas-1',
      status: 'failed',
      attempts: 2,
      progress: 80,
      error: 'upstream failed',
      credits: 12.5,
      billing: {
        orderId: 'order-1',
        status: 'paid',
        amountMicrocredits: 12_500_000,
        chargedMicrocredits: 0,
        refundedMicrocredits: 0,
        amountCredits: 12.5,
        chargedCredits: null,
        refundedCredits: null,
      },
      media: [
        {
          mediaId: 'res-1',
          kind: 'image',
          url: '',
          thumbUrl: '',
          width: null,
          height: null,
          durationMillis: null,
          label: 'out.png',
          role: 'output',
        },
      ],
      actions: [{ name: 'retry', enabled: true, reason: null }],
      rawResult: '{"note":"raw"}',
      createdAt: 1000,
      updatedAt: 3000,
    })

    const merged = mergeTaskDetail(base, detail)
    expect(merged).toMatchObject({
      title: 'generate',
      capability: 'image',
      operation: 'generate',
      modelId: 'lm-1',
      modelKey: 'mock-image',
      modelName: 'Mock Image',
      canvasId: 'canvas-1',
      canvasName: 'Campaign',
      status: 'failed',
      attempts: 2,
      error: 'upstream failed',
      credits: 12.5,
      rawResult: '{"note":"raw"}',
      actions: [{ name: 'retry', enabled: true, reason: null }],
      updatedAt: 3000,
    })
    expect(merged.billing?.orderId).toBe('order-1')
    expect(merged.media[0]?.mediaId).toBe('res-1')
    // 快照是动作提示的权威，不保留列表上的空 actions。
    expect(base.actions).toEqual([])
  })

  test('无列表基线或任务 id 不一致时直接返回快照投影', () => {
    const detail = makeTask({ id: 'task-2', status: 'succeeded' })
    expect(mergeTaskDetail(null, detail)).toBe(detail)
    const otherBase = makeTask({ id: 'task-1' })
    expect(mergeTaskDetail(otherBase, detail)).toBe(detail)
  })
})
