import { describe, expect, test } from 'bun:test'
import {
  createLogicalModelAdapter,
  type LogicalModelDTO,
} from '@/capabilities/logicalmodel'
import type { WorkbenchAdapter } from '@/capabilities/workbench'
import type { FetchLike } from '@/foundation/http'
import { createWorkbenchCapabilityPorts } from './workbench-capability-ports'

interface Call {
  input: string
  init: RequestInit
}

function fakeFetch(handler: (input: string, init: RequestInit) => Response) {
  const calls: Call[] = []
  const fetchImpl = (async (input: string, init: RequestInit) => {
    calls.push({ input, init })
    return handler(input, init)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function publicModel(
  overrides: Pick<LogicalModelDTO, 'id' | 'code' | 'name' | 'capability'> &
    Partial<LogicalModelDTO>,
): LogicalModelDTO {
  return {
    enabled: true,
    sort_order: 0,
    revision_sequence: 1,
    active_revision_id: 'rev-1',
    unit_price_microcredits: 0,
    input_price_microcredits: 0,
    output_price_microcredits: 0,
    cached_price_microcredits: 0,
    cache_write_price_microcredits: 0,
    created_at: '2026-12-19T00:00:00Z',
    updated_at: '2026-12-19T00:00:00Z',
    ...overrides,
  }
}

const workbench: Pick<WorkbenchAdapter, 'listTools' | 'listPresets' | 'submitTask' | 'listTasks'> = {
  listTools: async () => [],
  listPresets: async () => [],
  submitTask: async () => ({ task_id: 't1', submission_id: 's1', replayed: false }),
  listTasks: async () => ({ items: [], total: 0 }),
}

describe('app/adapters workbench capability ports', () => {
  test('非管理员经公共 /api/models 载入模型；过滤 disabled / 非当前 kind，不碰管理员端点', async () => {
    const publicModels = [
      publicModel({ id: 'lm-image', code: 'flux-image', name: 'Flux Image', capability: 'image' }),
      publicModel({ id: 'lm-video', code: 'veo-video', name: 'Veo Video', capability: 'video' }),
      publicModel({
        id: 'lm-disabled',
        code: 'off-image',
        name: 'Disabled Image',
        capability: 'image',
        enabled: false,
      }),
      publicModel({ id: 'lm-audio', code: 'audio-x', name: 'Audio X', capability: 'audio' }),
      publicModel({ id: 'lm-blank', code: 'blank-image', name: '', capability: 'image' }),
    ]
    const { fetchImpl, calls } = fakeFetch((input, init) => {
      if (input === '/admin/logical-models') {
        return jsonResponse(403, { code: 'logicalmodel.forbidden', message: 'admin required' })
      }
      if (input === '/api/models' && init.method === 'GET') {
        return jsonResponse(200, publicModels)
      }
      throw new Error(`unexpected request: ${init.method} ${input}`)
    })
    const models = createLogicalModelAdapter({ baseUrl: '', fetchImpl })
    const ports = createWorkbenchCapabilityPorts(workbench, models)
    const controller = new AbortController()

    const images = await ports.catalog.listModels('image', controller.signal)
    const videos = await ports.catalog.listModels('video')

    expect(images).toEqual([
      { id: 'flux-image', label: 'Flux Image', kind: 'image' },
      { id: 'blank-image', label: 'blank-image', kind: 'image' },
    ])
    expect(videos).toEqual([{ id: 'veo-video', label: 'Veo Video', kind: 'video' }])
    expect(calls.map((call) => call.input)).toEqual(['/api/models', '/api/models'])
    expect(calls.map((call) => call.input)).not.toContain('/admin/logical-models')
    expect(calls.every((call) => call.init.method === 'GET')).toBe(true)
    expect(calls.every((call) => call.init.credentials === 'include')).toBe(true)
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('公共目录失败时向调用方暴露分类错误，不伪造空候选或成功', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(503, { code: 'logicalmodel.unavailable', message: 'temporarily unavailable' }),
    )
    const models = createLogicalModelAdapter({ baseUrl: '', fetchImpl })
    const ports = createWorkbenchCapabilityPorts(workbench, models)

    await expect(ports.catalog.listModels('image')).rejects.toMatchObject({
      kind: 'unavailable',
      status: 503,
      code: 'logicalmodel.unavailable',
    })
  })

  test('listSpecs 保持诚实空数组；retry / cancel 保持 unavailable 失败', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const models = createLogicalModelAdapter({ baseUrl: '', fetchImpl })
    const ports = createWorkbenchCapabilityPorts(workbench, models)

    await expect(ports.catalog.listSpecs('image')).resolves.toEqual([])
    await expect(ports.generation.retry('batch-1')).resolves.toEqual({
      ok: false,
      failure: { reason: 'unavailable', message: null },
    })
    await expect(ports.generation.cancel('batch-1')).resolves.toEqual({
      ok: false,
      failure: { reason: 'unavailable', message: null },
    })
    expect(calls).toHaveLength(0)
  })
})
