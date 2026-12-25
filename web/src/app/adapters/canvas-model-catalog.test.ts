import { describe, expect, test } from 'bun:test'
import type {
  FrontendModelSummaryDTO,
  LogicalModelCatalogPort,
  LogicalModelDTO,
  LogicalModelDetailDTO,
} from '@/capabilities/logicalmodel'
import { createCanvasModelCatalogAdapter, parseCanvasModelCapability } from './canvas-model-catalog'

const IMAGE_MODEL: LogicalModelDTO = {
  id: 'lm-image',
  code: 'canvas-image',
  name: 'Canvas Image',
  capability: 'image',
  enabled: true,
  sort_order: 1,
  revision_sequence: 1,
  active_revision_id: 'rev-1',
  unit_price_microcredits: 0,
  input_price_microcredits: 0,
  output_price_microcredits: 0,
  cached_price_microcredits: 0,
  cache_write_price_microcredits: 0,
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
}

/** 公共目录摘要行（`GET /api/models`）；目录候选只携带 summary 字段。 */
const IMAGE_SUMMARY: FrontendModelSummaryDTO = {
  id: 'lm-image',
  code: 'canvas-image',
  name: 'Canvas Image',
  capability: 'image',
  sort_order: 1,
}

const DETAIL: LogicalModelDetailDTO = {
  model: IMAGE_MODEL,
  revision: {
    id: 'rev-1',
    logical_model_id: 'lm-image',
    version: 1,
    capability_spec_json: JSON.stringify({
      version: 1,
      capability: 'image',
      operations: ['text_to_image'],
      options: {
        ratio: { values: ['1:1', '16:9', '4:3'] },
        resolution: { values: ['1k', '2k'] },
        quality: { values: ['low', 'high'] },
      },
      resolutions: [{ name: '720p', width: 1280, height: 720 }],
    }),
    default_options_json: JSON.stringify({ ratio: '16:9', quality: 'high' }),
    created_by: 'admin',
    created_at: '2026-12-01T00:00:00Z',
  },
  routes: [],
  price_skus: [],
}

describe('canvas model catalog adapter', () => {
  test('listModels 投影公共目录行（候选值 = code）', async () => {
    const port: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'> = {
      async listCatalog() {
        return [IMAGE_SUMMARY]
      },
      async getCatalogModel() {
        return DETAIL
      },
    }
    const adapter = createCanvasModelCatalogAdapter(port)
    expect(await adapter.listModels()).toEqual([
      {
        ref: 'canvas-image',
        id: 'lm-image',
        code: 'canvas-image',
        name: 'Canvas Image',
        capability: 'image',
      },
    ])
  })

  test('capability 按 code 或 id 解析发布修订，映射 options / defaults / resolution presets', async () => {
    const requested: string[] = []
    const port: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'> = {
      async listCatalog() {
        return [IMAGE_SUMMARY]
      },
      async getCatalogModel(code) {
        requested.push(code)
        return DETAIL
      },
    }
    const adapter = createCanvasModelCatalogAdapter(port)
    for (const ref of ['canvas-image', 'lm-image']) {
      const capability = await adapter.capability(ref)
      expect(capability.modelRef).toBe(ref)
      expect(capability.capability).toBe('image')
      expect(capability.options['ratio']).toEqual({
        values: ['1:1', '16:9', '4:3'],
        default: '16:9',
        min: undefined,
        max: undefined,
        step: undefined,
      })
      expect(capability.options['quality']?.default).toBe('high')
      expect(capability.options['resolution']?.values).toEqual(['1k', '2k'])
    }
    // 公共详情端点按 code 查，ID 引用也归一到 code；同一模型能力只请求一次（前端缓存）。
    expect(requested).toEqual(['canvas-image'])
  })

  test('前端数据一次拉取：多次 capability / 切模型复用缓存，不重复请求目录与详情', async () => {
    let listCalls = 0
    let detailCalls = 0
    const port: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'> = {
      async listCatalog() {
        listCalls += 1
        return [IMAGE_SUMMARY]
      },
      async getCatalogModel() {
        detailCalls += 1
        return DETAIL
      },
    }
    const adapter = createCanvasModelCatalogAdapter(port)
    await Promise.all([adapter.listModels(), adapter.listModels()])
    const capabilities = await Promise.all([
      adapter.capability('canvas-image'),
      adapter.capability('lm-image'),
      adapter.capability('canvas-image'),
    ])
    await adapter.capability('lm-image')
    expect(listCalls).toBe(1)
    expect(detailCalls).toBe(1)
    expect(capabilities.map((item) => item.modelRef)).toEqual(['canvas-image', 'lm-image', 'canvas-image'])
  })

  test('详情请求失败不缓存：下次调用允许重试', async () => {
    let detailCalls = 0
    const port: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'> = {
      async listCatalog() {
        return [IMAGE_SUMMARY]
      },
      async getCatalogModel() {
        detailCalls += 1
        if (detailCalls === 1) throw new Error('temporary')
        return DETAIL
      },
    }
    const adapter = createCanvasModelCatalogAdapter(port)
    await expect(adapter.capability('canvas-image')).rejects.toThrow()
    const capability = await adapter.capability('canvas-image')
    expect(capability.options['ratio']?.values).toEqual(['1:1', '16:9', '4:3'])
    expect(detailCalls).toBe(2)
  })

  test('无显式 resolution options 时回退 resolutions presets；无 options 解析失败', async () => {
    const capability = parseCanvasModelCapability('ref', 'video', {
      capability_spec_json: JSON.stringify({
        version: 1,
        capability: 'video',
        resolutions: [{ name: '720p', width: 1280, height: 720 }, { width: 1024, height: 1024 }],
      }),
      default_options_json: JSON.stringify({ resolution: '720p' }),
    })
    expect(capability.options['resolution']).toEqual({ values: ['720p', '1024x1024'], default: '720p' })

    expect(() =>
      parseCanvasModelCapability('ref', 'image', {
        capability_spec_json: '{"version":1,"capability":"image"}',
        default_options_json: '{}',
      }),
    ).toThrow()
    expect(() =>
      parseCanvasModelCapability('ref', 'image', {
        capability_spec_json: '{bad',
        default_options_json: '{}',
      }),
    ).toThrow()
  })

  test('无修订 / 目录未找到模型时抛错（不伪造候选）', async () => {
    const detailWithoutRevision: LogicalModelDetailDTO = { ...DETAIL, revision: undefined }
    const noRevSummary: FrontendModelSummaryDTO = { ...IMAGE_SUMMARY, id: 'lm-2', code: 'no-rev' }
    const port: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'> = {
      async listCatalog() {
        return [noRevSummary]
      },
      async getCatalogModel(code) {
        if (code === 'no-rev') return detailWithoutRevision
        return DETAIL
      },
    }
    const adapter = createCanvasModelCatalogAdapter(port)
    await expect(adapter.capability('no-rev')).rejects.toThrow()
    await expect(adapter.capability('missing')).rejects.toThrow()
  })
})