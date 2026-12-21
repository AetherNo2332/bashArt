import { describe, expect, test } from 'bun:test'
import type { LogicalModelCatalogPort, LogicalModelDTO } from '@/capabilities/logicalmodel'
import {
  createUnavailableCreationPorts,
  type CreationPorts,
  type SubmissionRequest,
} from '@/features/creation'
import { createCreationCapabilityPorts } from './creation-capability-ports'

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

const publicReader = {
  welcomeEnabled: async () => true,
}

const SUBMISSION: SubmissionRequest = {
  mode: 'image',
  prompt: 'a cup on a table',
  modelId: 'flux-image',
  references: [],
  count: 1,
  ratio: '1:1',
}

describe('app/adapters creation capability ports', () => {
  test('listModels 把公共模型目录按 enabled + capability 映射为真实候选，不伪造能力', async () => {
    const models: LogicalModelDTO[] = [
      publicModel({ id: 'lm-image-1', code: 'flux-image', name: 'Flux Image', capability: 'image' }),
      publicModel({ id: 'lm-video-1', code: 'veo-video', name: 'Veo Video', capability: 'video' }),
      publicModel({ id: 'lm-text-1', code: 'writer-text', name: 'Writer', capability: 'text' }),
      publicModel({
        id: 'lm-disabled',
        code: 'off-image',
        name: 'Disabled Image',
        capability: 'image',
        enabled: false,
      }),
      publicModel({ id: 'lm-audio', code: 'audio-x', name: 'Audio X', capability: 'audio' }),
      publicModel({ id: 'lm-image-2', code: 'blank-image', name: '', capability: 'image' }),
    ]
    const signals: Array<AbortSignal | undefined> = []
    const catalog: Pick<LogicalModelCatalogPort, 'listCatalog'> = {
      async listCatalog(signal) {
        signals.push(signal)
        return models
      },
    }
    const ports = createCreationCapabilityPorts(
      publicReader,
      createUnavailableCreationPorts(),
      catalog,
    )
    const controller = new AbortController()

    await expect(ports.listModels('image', controller.signal)).resolves.toEqual([
      { id: 'flux-image', label: 'Flux Image', capability: 'image' },
      { id: 'blank-image', label: 'blank-image', capability: 'image' },
    ])
    await expect(ports.listModels('video')).resolves.toEqual([
      { id: 'veo-video', label: 'Veo Video', capability: 'video' },
    ])
    await expect(ports.listModels('text')).resolves.toEqual([
      { id: 'writer-text', label: 'Writer', capability: 'text' },
    ])
    await expect(ports.listModels('agent')).resolves.toEqual([])
    expect(signals[0]).toBe(controller.signal)
  })

  test('available 保持 false，提交 / 报价 / 历史等未接轴沿用 fallback 诚实降级', async () => {
    const models = [publicModel({ id: 'lm-1', code: 'flux-image', name: 'Flux Image', capability: 'image' })]
    const ports = createCreationCapabilityPorts(
      publicReader,
      createUnavailableCreationPorts(),
      { listCatalog: async () => models },
    )

    expect(ports.available).toBe(false)
    await expect(ports.listModels('image')).resolves.toEqual([
      { id: 'flux-image', label: 'Flux Image', capability: 'image' },
    ])
    await expect(ports.submitGeneration(SUBMISSION)).resolves.toBeNull()
    await expect(ports.estimateQuote(SUBMISSION)).resolves.toEqual({
      available: false,
      credits: null,
      note: '',
    })
    await expect(ports.listTemplates()).resolves.toEqual([])
    await expect(ports.listHistory()).resolves.toEqual([])
    await expect(ports.renameConversation('c1', 'new title')).resolves.toBe(false)
    await expect(ports.deleteConversation('c1')).resolves.toBe(false)
    await expect(ports.exportConversation('c1')).resolves.toBeNull()
    await expect(ports.handoffToCanvas('c1')).resolves.toBeNull()
    await expect(ports.welcomeEnabled()).resolves.toBe(true)
  })

  test('保留现有两参签名：默认经公共 /api/models 读取，不请求管理员端点', async () => {
    const originalFetch = globalThis.fetch
    const calls: Array<{ input: string; init: RequestInit }> = []
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ input: String(input), init: init ?? {} })
      return new Response(
        JSON.stringify([
          publicModel({
            id: 'lm-image',
            code: 'flux-image',
            name: 'Flux Image',
            capability: 'image',
          }),
        ]),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }) as typeof fetch
    try {
      const ports: CreationPorts = createCreationCapabilityPorts(
        publicReader,
        createUnavailableCreationPorts(),
      )
      const controller = new AbortController()
      await expect(ports.listModels('image', controller.signal)).resolves.toEqual([
        { id: 'flux-image', label: 'Flux Image', capability: 'image' },
      ])
      expect(calls).toHaveLength(1)
      expect(calls[0]?.input).toBe('/api/models')
      expect(calls[0]?.init.method).toBe('GET')
      expect(calls[0]?.init.credentials).toBe('include')
      expect(calls[0]?.init.signal).toBe(controller.signal)
      expect(calls[0]?.input).not.toContain('/admin/')
    } finally {
      globalThis.fetch = originalFetch
    }
  })
})
