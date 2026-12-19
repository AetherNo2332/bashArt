import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createLogicalModelAdapter, type LogicalModelAdapter } from './adapter'
import type { AdminModelDTO, UserGroupWire, UserGroupWriteInput } from './contracts'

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

describe('capabilities/logicalmodel adapter', () => {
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
})
