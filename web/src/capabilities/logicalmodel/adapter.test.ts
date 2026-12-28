import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createLogicalModelAdapter, type LogicalModelAdapter } from './adapter'
import type {
  AdminModelDTO,
  AdminLogicalModelDetailDTO,
  LogicalModelError,
  LogicalModelDTO,
  FrontendModelSummaryDTO,
  LogicalModelDetailDTO,
  LogicalModelPriceSKUDTO,
  LogicalModelRevisionDTO,
  LogicalModelRouteDTO,
  LogicalModelWriteInput,
  LogicalPriceSKUWriteInput,
  LogicalRevisionPublishInput,
  LogicalRouteWriteInput,
  UserGroupWire,
  UserGroupWriteInput,
} from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): LogicalModelAdapter {
  return createLogicalModelAdapter({ baseUrl, fetchImpl })
}

const GROUP_WIRE: UserGroupWire = {
  id: 'g1',
  code: 'default',
  name: '默认分组',
  description: 'default group',
  badge_label: 'Default',
  badge_style: 'solid',
  sort_order: 0,
  ratio_basis_points: 10000,
  points_per_usd: 1,
  points_per_cny: 100,
  all_channels: true,
  model_overrides: [],
  channel_ids: ['ch-1'],
  is_default: true,
  override_count: 0,
  user_count: 12,
  created_at: '2026-12-19T00:00:00Z',
  updated_at: '2026-12-19T00:00:00Z',
}

const PUBLIC_MODEL: LogicalModelDTO = {
  id: 'lm1',
  code: 'hero-video',
  name: 'Hero Video',
  icon: 'sparkles',
  description: 'cinematic video model',
  capability: 'video',
  enabled: true,
  sort_order: 2,
  revision_sequence: 3,
  active_revision_id: 'rev-1',
  source_channel_model_id: 'channel-model-1',
  price_policy: 'channel',
  billing_mode: 'per_call',
  unit_price_microcredits: 120000,
  input_token_price_microcredits: 0,
  output_token_price_microcredits: 0,
  cached_token_price_microcredits: 0,
  cache_write_token_price_microcredits: 0,
  legacy_model_ids: ['legacy-hero'],
  created_at: '2026-12-14T12:00:00Z',
  updated_at: '2026-12-14T12:30:00Z',
}

/** 公共目录摘要行（`GET /api/models`）：只携带 summary 字段。 */
const PUBLIC_SUMMARY: FrontendModelSummaryDTO = {
  id: 'lm1',
  code: 'hero-video',
  name: 'Hero Video',
  capability: 'video',
  sort_order: 2,
}

const PUBLIC_REVISION: LogicalModelRevisionDTO = {
  id: 'rev-1',
  logical_model_id: 'lm1',
  version: 3,
  capability_spec: { capability: 'video', operations: ['text_to_video'] },
  default_options: { duration: 5 },
  created_by: 'admin-1',
  created_at: '2026-12-14T12:30:00Z',
}

const PUBLIC_ROUTE: LogicalModelRouteDTO = {
  id: 'route-1',
  logical_model_revision_id: 'rev-1',
  channel_model_id: 'channel-model-1',
  enabled: true,
  priority: 10,
  weight: 100,
  created_at: '2026-12-14T12:31:00Z',
  updated_at: '2026-12-14T12:31:00Z',
}

const PRICE_SKU: LogicalModelPriceSKUDTO = {
  id: 'sku-1',
  logical_model_revision_id: 'rev-1',
  code: 'standard',
  name: '标准',
  selector_key: 'duration',
  selector: { lte: 5 },
  billing_mode: 'per_call',
  unit_price_microcredits: 120000,
  input_token_price_microcredits: 1,
  output_token_price_microcredits: 2,
  cached_token_price_microcredits: 3,
  priority: 10,
  enabled: true,
  version: 1,
  created_at: '2026-12-14T12:31:00Z',
  updated_at: '2026-12-14T12:31:00Z',
}

const ADMIN_ROUTE: AdminLogicalModelDetailDTO['routes'][number] = {
  route_id: 'route-1',
  channel_model_id: 'channel-model-1',
  channel_id: 'channel-1',
  enabled: true,
  priority: 10,
  weight: 100,
  channel_enabled: true,
  channel_model_enabled: true,
  capability_conflict: false,
  reason: '',
}

const MODEL_INPUT: LogicalModelWriteInput = {
  code: 'hero-video',
  name: 'Hero Video',
  icon: 'sparkles',
  description: 'cinematic video model',
  capability: 'video',
  enabled: true,
  sortOrder: 2,
  pricePolicy: 'channel',
  billingMode: 'per_call',
}

describe('capabilities/logicalmodel adapter', () => {
  test('listCatalog 读取公共 /api/models，不经过管理员端点并只返回摘要字段', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [PUBLIC_SUMMARY]))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const got = await adapter.listCatalog(controller.signal)

    expect(got).toEqual([PUBLIC_SUMMARY])
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/models')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls.map((call) => call.input)).not.toContain('/admin/logical-models')
  })

  test('listCatalog 把 null 响应归一为空数组，并统一拼接 baseUrl', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, null))
    const adapter = makeAdapter(fetchImpl, '/proxy')

    await expect(adapter.listCatalog()).resolves.toEqual([])
    expect(calls[0]?.input).toBe('/proxy/models')
  })

  test('baseUrl=/api（能力包默认运行时）时公共目录与后台轴统一拼出 /api 前缀', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/api/models') return jsonResponse(200, [PUBLIC_SUMMARY])
      if (input === '/api/admin/logical-models') return jsonResponse(200, [])
      throw new Error(`unexpected request: ${input}`)
    })
    const adapter = makeAdapter(fetchImpl, '/api')

    await expect(adapter.listCatalog()).resolves.toEqual([PUBLIC_SUMMARY])
    await adapter.listModels()

    expect(calls.map((call) => call.input)).toEqual(['/api/models', '/api/admin/logical-models'])
  })

  test('getCatalogModel 读取 /api/models/{code} 并保留 model / revision / routes', async () => {
    const detail: LogicalModelDetailDTO = {
      model: PUBLIC_MODEL,
      revision: PUBLIC_REVISION,
      routes: [PUBLIC_ROUTE],
      price_skus: [],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, detail))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const got = await adapter.getCatalogModel('hero-video', controller.signal)

    expect(got).toEqual(detail)
    expect(calls[0]?.input).toBe('/api/models/hero-video')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('getCatalogModel 空 code 在发请求前拒绝为 invalid，不误落到公共列表端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.getCatalogModel('   ')).rejects.toMatchObject({ kind: 'invalid' })
    expect(calls).toHaveLength(0)
  })

  test('公共 404 归一为 route 并保留后端原始 code；listCatalog 网络失败归一为 network', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(404, { code: 'logicalmodel.error', message: 'logicalmodel: not found' }),
    )
    const missing = makeAdapter(fetchImpl)
    await expect(missing.getCatalogModel('missing')).rejects.toMatchObject({
      kind: 'route',
      status: 404,
      code: 'logicalmodel.error',
    })

    const { fetchImpl: unavailableFetch } = fakeFetch(() =>
      jsonResponse(503, { code: 'logicalmodel.unavailable', message: 'temporarily unavailable' }),
    )
    await expect(makeAdapter(unavailableFetch).listCatalog()).rejects.toMatchObject({
      kind: 'unavailable',
      status: 503,
      code: 'logicalmodel.unavailable',
    })

    const networkFetch = (async () => {
      throw new Error('network down')
    }) as unknown as FetchLike
    await expect(makeAdapter(networkFetch).listCatalog()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
    })
  })

  test('listModels 读取后台模型投影：GET /admin/logical-models 并透传完整 wire 行', async () => {
    const model: AdminModelDTO = {
      id: 'lm1',
      code: 'hero-video',
      name: 'Hero Video',
      icon: 'sparkles',
      description: 'cinematic video model',
      capability: 'video',
      enabled: true,
      sort_order: 2,
      revision_sequence: 3,
      unit_price_microcredits: 120000,
      capability_spec: { capability: 'video', operations: ['text_to_video'] },
      route_available: true,
      updated_at: '2026-12-14T12:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [model]))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listModels()
    expect(got).toEqual([model])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/logical-models')
  })

  test('listModels 原样透传 icon/description/sort_order/unit_price_microcredits/capability_spec，不解析 spec、不补降级值', async () => {
    const spec = { capability: 'video', operations: ['text_to_video'] }
    const withSpec: AdminModelDTO = {
      id: 'lm1',
      code: 'hero-video',
      name: 'Hero Video',
      icon: 'sparkles',
      description: 'cinematic video model',
      capability: 'video',
      enabled: true,
      sort_order: 2,
      revision_sequence: 3,
      unit_price_microcredits: 120000,
      capability_spec: spec,
      route_available: true,
      updated_at: '2026-12-14T12:00:00Z',
    }
    // 无 active revision：wire 省略 capability_spec 键；适配器不得注入空 spec 或兜底摘要。
    const noSpecKey: AdminModelDTO = {
      id: 'lm2',
      code: 'img-model',
      name: 'Image Model',
      capability: 'image',
      enabled: false,
      sort_order: 5,
      revision_sequence: 0,
      unit_price_microcredits: 0,
      route_available: false,
      updated_at: '2026-12-14T12:30:00Z',
    }
    // 空对象 spec 形态：原样透传空对象，不解析、不替换。
    const emptySpec: AdminModelDTO = {
      ...noSpecKey,
      id: 'lm3',
      code: 'audio-model',
      capability: 'audio',
      sort_order: 9,
      capability_spec: {},
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [withSpec, noSpecKey, emptySpec]))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listModels()

    expect(got).toHaveLength(3)
    expect(got[0]).toMatchObject({
      icon: 'sparkles',
      description: 'cinematic video model',
      sort_order: 2,
      unit_price_microcredits: 120000,
      capability_spec: spec,
    })
    expect(got[1]?.icon).toBeUndefined()
    expect(got[1]?.description).toBeUndefined()
    expect(got[1]?.sort_order).toBe(5)
    expect(got[1]?.unit_price_microcredits).toBe(0)
    expect(got[1]?.capability_spec).toBeUndefined()
    expect(got[2]?.sort_order).toBe(9)
    expect(got[2]?.unit_price_microcredits).toBe(0)
    expect(got[2]?.capability_spec).toEqual({})
    expect(calls[0]?.input).toBe('/admin/logical-models')
    expect(calls[0]?.init.method).toBe('GET')
  })

  test('listGroups 请求 /admin/user-groups 并把 wire 投影为 camelCase 分组', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [GROUP_WIRE]))
    const adapter = makeAdapter(fetchImpl)

    const groups = await adapter.listGroups()

    expect(groups).toHaveLength(1)
    expect(groups[0]).toMatchObject({
      id: 'g1',
      code: 'default',
      name: '默认分组',
      badgeLabel: 'Default',
      badgeStyle: 'solid',
      sortOrder: 0,
      ratioBasisPoints: 10000,
      pointsPerUsd: 1,
      pointsPerCny: 100,
      allChannels: true,
      createdAt: '2026-12-19T00:00:00Z',
    })
    expect(calls[0]?.input).toBe('/admin/user-groups')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('空目录返回空数组；baseUrl 拼接端点；AbortSignal 透传', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const groups = await adapter.listGroups(controller.signal)
    expect(groups).toEqual([])
    expect(calls[0]?.input).toBe('/api/admin/user-groups')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('403 分类为 forbidden；网络失败归一为 network', async () => {
    const { fetchImpl: forbiddenFetch } = fakeFetch(() =>
      jsonResponse(403, { code: 'logicalmodel.forbidden', message: 'denied' }),
    )
    const forbidden = makeAdapter(forbiddenFetch)
    await expect(forbidden.listGroups()).rejects.toMatchObject({ kind: 'forbidden', status: 403 })

    const networkFetch = (async () => {
      throw new Error('network down')
    }) as unknown as FetchLike
    const network = makeAdapter(networkFetch)
    await expect(network.listGroups()).rejects.toMatchObject({ kind: 'network' })
  })

  const GROUP_INPUT: UserGroupWriteInput = {
    code: 'vip',
    name: 'VIP 分组',
    description: '高价用户分组',
    badgeLabel: 'VIP',
    badgeStyle: 'solid',
    sortOrder: 1,
    ratioBasisPoints: 12000,
    pointsPerUsd: 2,
    pointsPerCny: 200,
    allChannels: false,
    modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
  }

  test('createGroup POST /admin/user-groups 并把 wire 投影回 camelCase', async () => {
    const created: UserGroupWire = {
      id: 'g2',
      code: 'vip',
      name: 'VIP 分组',
      description: '高价用户分组',
      badge_label: 'VIP',
      badge_style: 'solid',
      sort_order: 1,
      ratio_basis_points: 12000,
      points_per_usd: 2,
      points_per_cny: 200,
      all_channels: false,
      model_overrides: [],
      channel_ids: [],
      is_default: false,
      override_count: 1,
      user_count: 3,
      created_at: '',
      updated_at: '',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, created))
    const adapter = makeAdapter(fetchImpl)

    const group = await adapter.createGroup(GROUP_INPUT)

    expect(group).toMatchObject({ id: 'g2', code: 'vip', name: 'VIP 分组', ratioBasisPoints: 12000 })
    expect(calls[0]?.input).toBe('/admin/user-groups')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    const body = JSON.parse(String(calls[0]?.init.body))
    expect(body).toMatchObject({
      code: 'vip',
      name: 'VIP 分组',
      description: '高价用户分组',
      ratio_basis_points: 12000,
      points_per_usd: 2,
      points_per_cny: 200,
      all_channels: false,
      model_overrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
    })
  })

  test('updateGroup PUT /admin/user-groups/:id 提交写表单', async () => {
    const updated: UserGroupWire = { ...GROUP_WIRE, id: 'g1', name: '改名分组' }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, updated))
    const adapter = makeAdapter(fetchImpl)

    const group = await adapter.updateGroup('g1', GROUP_INPUT)

    expect(group.name).toBe('改名分组')
    expect(calls[0]?.input).toBe('/admin/user-groups/g1')
    expect(calls[0]?.init.method).toBe('PUT')
  })

  test('deleteGroup DELETE /admin/user-groups/:id 成功解析空回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { status: 'deleted' }))
    const adapter = makeAdapter(fetchImpl)

    await adapter.deleteGroup('g1')

    expect(calls[0]?.input).toBe('/admin/user-groups/g1')
    expect(calls[0]?.init.method).toBe('DELETE')
  })

  test('409 重复编码分类为 conflict，不假成功', async () => {
    const { fetchImpl: conflictFetch } = fakeFetch(() =>
      jsonResponse(409, { code: 'logicalmodel.error', message: 'code "vip" already exists' }),
    )
    const conflict = makeAdapter(conflictFetch)
    await expect(conflict.createGroup(GROUP_INPUT)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
    })
  })

  test('listGroupChannels GET /admin/user-groups/:id/channels 读取显式授权（缺字段回落空数组）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { channel_ids: ['ch-1', 'ch-2'] }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')

    const grants = await adapter.listGroupChannels('g1')
    expect(grants).toEqual(['ch-1', 'ch-2'])
    expect(calls[0]?.input).toBe('/api/admin/user-groups/g1/channels')
    expect(calls[0]?.init.method).toBe('GET')

    const missingFetch = fakeFetch(() => jsonResponse(200, {}))
    await expect(makeAdapter(missingFetch.fetchImpl).listGroupChannels('g1')).resolves.toEqual([])
  })

  test('replaceGroupChannels PUT /admin/user-groups/:id/channels 提交 channel_ids', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { id: 'g1' }))
    const adapter = makeAdapter(fetchImpl, '/api')

    await adapter.replaceGroupChannels('g1', ['ch-1', 'ch-2'])
    expect(calls[0]?.input).toBe('/api/admin/user-groups/g1/channels')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ channel_ids: ['ch-1', 'ch-2'] })
  })

  test('createModel POST /admin/logical-models，camelCase 写表单翻译为 snake_case 并返回 DTO', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, PUBLIC_MODEL))
    const adapter = makeAdapter(fetchImpl)
    const controller = new AbortController()

    const got = await adapter.createModel(MODEL_INPUT, controller.signal)

    expect(got).toEqual(PUBLIC_MODEL)
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/admin/logical-models')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    const body = JSON.parse(String(calls[0]?.init.body))
    expect(body).toMatchObject({
      code: 'hero-video',
      name: 'Hero Video',
      icon: 'sparkles',
      description: 'cinematic video model',
      capability: 'video',
      enabled: true,
      sort_order: 2,
      price_policy: 'channel',
      billing_mode: 'per_call',
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
    })
    expect(body).not.toHaveProperty('sortOrder')
    expect(body).not.toHaveProperty('id')
  })

  test('updateModel PUT /admin/logical-models/:id，id 经 encode 且 body 含翻译字段', async () => {
    const updated = { ...PUBLIC_MODEL, name: 'New Name' }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, updated))
    const adapter = makeAdapter(fetchImpl, '/api')

    const got = await adapter.updateModel('model/1', MODEL_INPUT)

    expect(got.name).toBe('New Name')
    expect(calls[0]?.input).toBe('/api/admin/logical-models/model%2F1')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.credentials).toBe('include')
    const body = JSON.parse(String(calls[0]?.init.body))
    expect(body).toMatchObject({
      code: 'hero-video',
      name: 'Hero Video',
      sort_order: 2,
      enabled: true,
    })
    expect(body).not.toHaveProperty('sortOrder')
  })

  test('publishRevision POST .../revisions，body 用 capability_spec/default_options 对象提交', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, PUBLIC_REVISION))
    const adapter = makeAdapter(fetchImpl)
    const input: LogicalRevisionPublishInput = {
      capabilitySpec: { capability: 'video' },
      defaultOptions: {},
    }

    const got = await adapter.publishRevision('lm1', input)

    expect(got).toEqual(PUBLIC_REVISION)
    expect(calls[0]?.input).toBe('/admin/logical-models/lm1/revisions')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      capability_spec: { capability: 'video' },
      default_options: {},
    })
  })

  test('saveRoute POST /admin/logical-routes，wire 字段 snake_case 且 id 有值才下发', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, PUBLIC_ROUTE))
    const adapter = makeAdapter(fetchImpl)
    const input: LogicalRouteWriteInput = {
      id: 'route-1',
      logicalModelRevisionId: 'rev-1',
      channelModelId: 'channel-model-1',
      enabled: true,
      priority: 10,
      weight: 100,
    }

    const got = await adapter.saveRoute(input)

    expect(got).toEqual(PUBLIC_ROUTE)
    expect(calls[0]?.input).toBe('/admin/logical-routes')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      id: 'route-1',
      logical_model_revision_id: 'rev-1',
      channel_model_id: 'channel-model-1',
      enabled: true,
      priority: 10,
      weight: 100,
    })

    const fresh = fakeFetch(() => jsonResponse(200, PUBLIC_ROUTE))
    await makeAdapter(fresh.fetchImpl).saveRoute({ ...input, id: undefined })
    expect(JSON.parse(String(fresh.calls[0]?.init.body))).not.toHaveProperty('id')
  })

  test('savePriceSKU POST /admin/logical-price-skus，价格字段 snake_case 且 id 有值才下发', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, PRICE_SKU))
    const adapter = makeAdapter(fetchImpl)
    const input: LogicalPriceSKUWriteInput = {
      id: 'sku-1',
      logicalModelRevisionId: 'rev-1',
      code: 'standard',
      name: '标准',
      selectorKey: 'duration',
      selector: { lte: 5 },
      billingMode: 'per_call',
      unitPriceMicrocredits: 120000,
      inputTokenPriceMicrocredits: 1,
      outputTokenPriceMicrocredits: 2,
      cachedTokenPriceMicrocredits: 3,
      priority: 10,
      enabled: true,
    }

    const got = await adapter.savePriceSKU(input)

    expect(got).toEqual(PRICE_SKU)
    expect(calls[0]?.input).toBe('/admin/logical-price-skus')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      id: 'sku-1',
      logical_model_revision_id: 'rev-1',
      code: 'standard',
      name: '标准',
      selector_key: 'duration',
      selector: { lte: 5 },
      billing_mode: 'per_call',
      unit_price_microcredits: 120000,
      input_token_price_microcredits: 1,
      output_token_price_microcredits: 2,
      cached_token_price_microcredits: 3,
      priority: 10,
      enabled: true,
    })
  })

  test('archiveModel / deleteRoute / deletePriceSKU 走 DELETE 且 id 经 encode', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { status: 'archived' }))
    const adapter = makeAdapter(fetchImpl, '/api')

    await expect(adapter.archiveModel('lm/1')).resolves.toBeUndefined()
    await expect(adapter.deleteRoute('route/1')).resolves.toBeUndefined()
    await expect(adapter.deletePriceSKU('sku/1')).resolves.toBeUndefined()

    expect(calls.map((c) => c.input)).toEqual([
      '/api/admin/logical-models/lm%2F1',
      '/api/admin/logical-routes/route%2F1',
      '/api/admin/logical-price-skus/sku%2F1',
    ])
    expect(calls.every((c) => c.init.method === 'DELETE')).toBe(true)
    expect(calls.every((c) => c.init.credentials === 'include')).toBe(true)
  })

  test('getAdminModelDetail GET .../detail，routes/price_skus 归一化、投影字段透传且 revision 可选', async () => {
    const full: AdminLogicalModelDetailDTO = {
      model: PUBLIC_MODEL,
      revision: PUBLIC_REVISION,
      routes: [ADMIN_ROUTE],
      price_skus: [PRICE_SKU],
      route_available: true,
      route_error: '',
      capability_source_error: '',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, full))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const got = await adapter.getAdminModelDetail('lm1', controller.signal)

    expect(got).toEqual(full)
    expect(calls[0]?.input).toBe('/api/admin/logical-models/lm1/detail')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)

    const nullFetch = fakeFetch(() =>
      jsonResponse(200, {
        model: PUBLIC_MODEL,
        routes: null,
        price_skus: null,
        route_available: false,
        route_error: 'no route',
        capability_source_error: 'no source',
      }),
    )
    const normalized = await makeAdapter(nullFetch.fetchImpl).getAdminModelDetail('lm1')
    expect(normalized.routes).toEqual([])
    expect(normalized.price_skus).toEqual([])
    expect(normalized.revision).toBeUndefined()
    expect(normalized.route_available).toBe(false)
    expect(normalized.route_error).toBe('no route')
    expect(normalized.capability_source_error).toBe('no source')
  })

  test('写端点 409 分类为 conflict，不吞错、不假成功', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(409, { code: 'logicalmodel.error', message: 'code already exists' }),
    )
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.createModel(MODEL_INPUT)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
      code: 'logicalmodel.error',
    })
  })
})

describe('capabilities/logicalmodel 模型默认设定端口', () => {
  test('getDefault 走公共 /api/model-defaults?capability=，解析 found/model_id/scope', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { model_id: 'lm1', scope: 'user', found: true }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const got = await adapter.getDefault('image', controller.signal)

    expect(got).toEqual({ modelId: 'lm1', scope: 'user', found: true, revision: 0 })
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/model-defaults?capability=image')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('getDefault 未设置返回 found=false 且 revision=0，不伪造默认', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(200, { model_id: '', scope: '', found: false }),
    )
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.getDefault('video')).resolves.toEqual({
      modelId: '',
      scope: '',
      found: false,
      revision: 0,
    })
  })

  test('setDefault 写 user 级并带出 revision，连续写不复用 0 触发 CAS 冲突', async () => {
    const { fetchImpl, calls } = fakeFetch((input, init) => {
      if (init.method === 'GET') {
        return jsonResponse(200, { model_id: 'lm1', scope: 'user', found: true })
      }
      return jsonResponse(200, {
        model_id: 'lm2',
        scope: 'user',
        scope_id: 'u1',
        capability: 'image',
        revision: 1,
      })
    })
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const written = await adapter.setDefault('image', 'lm2', 0, controller.signal)

    expect(written).toEqual({ modelId: 'lm2', scope: 'user', found: true, revision: 1 })
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/model-defaults')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      capability: 'image',
      model_id: 'lm2',
      expected_revision: 0,
    })

    // 后端 GET 尚未下发 revision：适配器用写回水位续写，避免第二次写仍用 0。
    const current = await adapter.getDefault('image')
    expect(current.revision).toBe(1)
    expect(calls[1]?.input).toBe('/api/model-defaults?capability=image')
  })

  test('getDefault 优先采用 wire 下发的 revision（后端补字段后无需改前端）', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(200, { model_id: 'lm1', scope: 'user', found: true, revision: 7 }),
    )
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.getDefault('image')).resolves.toMatchObject({ revision: 7 })
  })

  test('setDefault 400 / 409 / 401 归一为 invalid / conflict / unauthenticated', async () => {
    const cases: Array<[number, LogicalModelError['kind']]> = [
      [400, 'invalid'],
      [409, 'conflict'],
      [401, 'unauthenticated'],
    ]
    for (const [status, kind] of cases) {
      const { fetchImpl } = fakeFetch(() =>
        jsonResponse(status, { code: 'logicalmodel.error', message: kind }),
      )
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.setDefault('image', 'lm1', 0)).rejects.toMatchObject({
        kind,
        status,
        code: 'logicalmodel.error',
      })
    }
  })

  test('空 capability / model_id 本地拒绝，不发请求', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, {}))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.getDefault('  ')).rejects.toMatchObject({ kind: 'invalid' })
    await expect(adapter.setDefault('image', '  ', 0)).rejects.toMatchObject({ kind: 'invalid' })
    expect(calls).toHaveLength(0)
  })
})

describe('capabilities/logicalmodel 系统默认模型管理端口', () => {
  test('listSystemDefaults 走 /admin/model-defaults?scope=system 并投影行字段', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, [
        { model_id: 'lm-image', scope: 'system', scope_id: '', capability: 'image', revision: 3 },
      ]),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const rows = await adapter.listSystemDefaults(controller.signal)

    expect(rows).toEqual([
      { modelId: 'lm-image', scope: 'system', scopeId: '', capability: 'image', revision: 3 },
    ])
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/admin/model-defaults?scope=system')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('listSystemDefaults 空载荷归一为 []，不伪造槽位', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(200, null))
    await expect(makeAdapter(fetchImpl).listSystemDefaults()).resolves.toEqual([])
  })

  test('setSystemDefault 下发 system 作用域与 CAS 期望版本，回执带新 revision', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        model_id: 'lm-video',
        scope: 'system',
        scope_id: '',
        capability: 'video',
        revision: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')

    const written = await adapter.setSystemDefault('video', 'lm-video', 4)

    expect(written).toEqual({
      modelId: 'lm-video',
      scope: 'system',
      scopeId: '',
      capability: 'video',
      revision: 5,
    })
    expect(calls[0]?.input).toBe('/api/admin/model-defaults')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      scope: 'system',
      scope_id: '',
      capability: 'video',
      model_id: 'lm-video',
      expected_revision: 4,
    })
  })

  test('setSystemDefault 409 归一为 conflict（CAS 冲突不吞成成功）', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(409, { code: 'logicalmodel.error', message: 'revision conflict' }),
    )
    await expect(
      makeAdapter(fetchImpl).setSystemDefault('video', 'lm-video', 1),
    ).rejects.toMatchObject({ kind: 'conflict', status: 409 })
  })

  test('系统默认写轴空 capability / model_id 本地拒绝，不发请求', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, {}))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.setSystemDefault('  ', 'lm1', 0)).rejects.toMatchObject({ kind: 'invalid' })
    await expect(adapter.setSystemDefault('image', '  ', 0)).rejects.toMatchObject({ kind: 'invalid' })
    expect(calls).toHaveLength(0)
  })
})

describe('capabilities/logicalmodel 线路模拟端口', () => {
  test('simulateModel POST 模拟端点并透传能力 / 操作 / 输入，回传候选结果', async () => {
    const result = {
      model_id: 'lm-1',
      capability: 'image',
      operation: 'text_to_image',
      product_match: true,
      product_match_reasons: ['pool open'],
      selected_route_id: 'route-1',
      candidates: [
        {
          route_id: 'route-1',
          channel_model_id: 'cm-1',
          channel_id: 'c1',
          enabled: true,
          priority: 5,
          weight: 9,
          channel_enabled: true,
          channel_model_enabled: true,
          in_pool: true,
          matched: true,
          selected: true,
          reasons: ['matched'],
        },
      ],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, result))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.simulateModel('lm-1', { capability: 'image', operation: 'text_to_image', input: { size: 1 } })

    expect(got).toEqual(result)
    expect(calls[0]?.input).toBe('/admin/logical-models/lm-1/simulate')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ capability: 'image', operation: 'text_to_image', input: { size: 1 } })
  })

  test('simulateModel 403 归一为 forbidden，不吞成成功', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(403, { code: 'logicalmodel.forbidden', message: 'denied' }))
    await expect(makeAdapter(fetchImpl).simulateModel('lm-1', { capability: 'image', operation: 'text_to_image' }))
      .rejects.toMatchObject({ kind: 'forbidden', status: 403 })
  })
})
