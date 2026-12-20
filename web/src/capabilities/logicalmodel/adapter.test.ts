import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createLogicalModelAdapter, type LogicalModelAdapter } from './adapter'
import type {
  AdminModelDTO,
  LogicalModelDTO,
  LogicalModelDetailDTO,
  LogicalModelRevisionDTO,
  LogicalModelRouteDTO,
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
  model_overrides_json: '',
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
  input_price_microcredits: 0,
  output_price_microcredits: 0,
  cached_price_microcredits: 0,
  cache_write_price_microcredits: 0,
  legacy_model_ids_json: '["legacy-hero"]',
  created_at: '2026-12-14T12:00:00Z',
  updated_at: '2026-12-14T12:30:00Z',
}

const PUBLIC_REVISION: LogicalModelRevisionDTO = {
  id: 'rev-1',
  logical_model_id: 'lm1',
  version: 3,
  capability_spec_json: '{"capability":"video","operations":["text_to_video"]}',
  default_options_json: '{"duration":5}',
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

describe('capabilities/logicalmodel adapter', () => {
  test('listCatalog 读取公共 /api/models，不经过管理员端点并保留公共 DTO 字段', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [PUBLIC_MODEL]))
    const adapter = makeAdapter(fetchImpl)
    const controller = new AbortController()

    const got = await adapter.listCatalog(controller.signal)

    expect(got).toEqual([PUBLIC_MODEL])
    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/models')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls.map((call) => call.input)).not.toContain('/admin/logical-models')
  })

  test('listCatalog 把 null 响应归一为空数组，并拼接 baseUrl', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, null))
    const adapter = makeAdapter(fetchImpl, '/proxy')

    await expect(adapter.listCatalog()).resolves.toEqual([])
    expect(calls[0]?.input).toBe('/proxy/api/models')
  })

  test('baseUrl=/api（能力包默认运行时）时公共目录不重复 /api 前缀，后台轴仍保留 /api/admin', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/api/models') return jsonResponse(200, [PUBLIC_MODEL])
      if (input === '/api/admin/logical-models') return jsonResponse(200, [])
      throw new Error(`unexpected request: ${input}`)
    })
    const adapter = makeAdapter(fetchImpl, '/api')

    await expect(adapter.listCatalog()).resolves.toEqual([PUBLIC_MODEL])
    await adapter.listModels()

    expect(calls.map((call) => call.input)).toEqual(['/api/models', '/api/admin/logical-models'])
  })

  test('getCatalogModel 读取 /api/models/{code} 并保留 model / revision / routes', async () => {
    const detail: LogicalModelDetailDTO = {
      model: PUBLIC_MODEL,
      revision: PUBLIC_REVISION,
      routes: [PUBLIC_ROUTE],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, detail))
    const adapter = makeAdapter(fetchImpl)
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

  test('listModels 读取后台模型投影并保留 wire 字段', async () => {
    const model: AdminModelDTO = {
      id: 'lm1',
      code: 'hero-video',
      name: 'Hero Video',
      capability: 'video',
      enabled: true,
      revision_sequence: 3,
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
    modelOverridesJson: '[{"modelKey":"video-x","ratioBasisPoints":20000}]',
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
      model_overrides_json: '',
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
      model_overrides_json: '[{"modelKey":"video-x","ratioBasisPoints":20000}]',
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
})
