import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createChannelAdminAdapter } from './adapter'
import type {
  AdminChannelDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  CallLogQueryUpstreamBatchResultDTO,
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

describe('capabilities/channeladmin adapter', () => {
  test('listChannels 读取渠道行并保留 wire 字段', async () => {
    const channel: AdminChannelDTO = {
      id: 'c1',
      scope: 'system',
      enabled: true,
      name: 'Primary',
      sort_order: 0,
      base_url: 'https://api.example.com',
      api_format: 'acme',
      concurrency_limit: 4,
      revision: 1,
      created_at: '2026-12-14T12:00:00Z',
      updated_at: '2026-12-14T12:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [channel]))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.listChannels()
    expect(got).toEqual([channel])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/channels?include_disabled=true')
  })

  test('listChannelModels 与 listChannelHealth 走各自只读端点', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.includes('/snapshot')) return jsonResponse(200, [])
      return jsonResponse(200, [])
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    await adapter.listChannelModels()
    await adapter.listChannelHealth()

    expect(calls.map((call) => call.input)).toEqual([
      '/admin/channel-models/snapshot?include_disabled=true',
      '/admin/channel-health',
    ])
  })

  test('listChannelModelHealth 无 channelId 时请求不带查询串并原样回传 DTO 数组', async () => {
    const snapshot: AdminChannelModelHealthDTO = {
      channel_id: 'c1',
      channel_name: 'Primary',
      model_key: 'model-key',
      requests_24h: 10,
      succeeded_24h: 9,
      failed_24h: 1,
      requests_7d: 70,
      succeeded_7d: 65,
      failed_7d: 5,
      p95_latency_ms_24h: 320,
      recent_results: [true, false, true],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [snapshot]))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.listChannelModelHealth()

    expect(got).toEqual([snapshot])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/channel-models/health')
  })

  test('listChannelModelHealth 带 channelId 时编码查询参数', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    await adapter.listChannelModelHealth('c1')
    await adapter.listChannelModelHealth('c 1')

    expect(calls[0]?.input).toBe('/admin/channel-models/health?channel_id=c1')
    expect(calls[1]?.input).toBe('/admin/channel-models/health?channel_id=c%201')
  })

  test('listChannelModelHealth 错误走现有 run 分类：503 归 unavailable', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(503, { code: 'channeladmin.error', message: 'outbound unavailable' }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const err = await adapter.listChannelModelHealth('c1').catch((e) => e)
    expect(err.kind).toBe('unavailable')
    expect(err.status).toBe(503)
  })

  test('toggle 投递启停状态并回写渠道模型 DTO', async () => {
    const model: AdminChannelModelDTO = {
      channel_id: 'c1',
      channel_name: 'Primary',
      channel_enabled: true,
      channel_model_id: 'm1',
      model_key: 'model-key',
      display_name: 'Model 1',
      provider_model_key: 'provider-model-key',
      channel_label: 'label',
      billing_mode: 'token',
      price_version: 1,
      price_currency: 'credits',
      capability_version: 1,
      capability: 'chat',
      protocol: 'openai',
      enabled: false,
      sort_order: 0,
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      price_configured: false,
      revision: 1,
      updated_at: '2026-12-19T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, model))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.toggleChannelModel('m1', false)

    expect(got).toEqual(model)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/channel-models/m1/toggle')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ enabled: false })
  })

  test('reorder 渠道与渠道模型分别投递排序 id 集合，写后回读取真实 revision', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.includes('/reorder')) return jsonResponse(200, { status: 'reordered' })
      if (input.includes('/snapshot')) {
        return jsonResponse(200, [{ channel_model_id: 'm1', revision: 4 }])
      }
      return jsonResponse(200, [{ id: 'c1', revision: 5 }])
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    await adapter.reorderChannels(['c2', 'c1'])
    await adapter.reorderChannelModels('c1', ['m2', 'm1'])

    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.input).toBe('/admin/channels/reorder')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ ids: ['c2', 'c1'] })
    expect(calls[1]?.init.method).toBe('PUT')
    expect(calls[1]?.input).toBe('/admin/channel-models/reorder')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ channel_id: 'c1', ids: ['m2', 'm1'] })
  })

  test('上游拉取 / 导入 / 探测走各自端点并保留 wire 形状', async () => {
    const candidate = { model_key: 'k1', display_name: 'Candidate 1', capability: 'chat', protocol: 'openai' }
    const probe = { ok: true, detail: 'reachable', probed_at: '2026-12-19T00:00:00Z' }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.endsWith('/upstream-fetch')) return jsonResponse(200, [candidate])
      if (input.endsWith('/upstream-import')) return jsonResponse(200, [])
      return jsonResponse(200, probe)
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const fetched = await adapter.fetchUpstreamModels('c1')
    const imported = await adapter.importUpstreamModels('c1', [candidate])
    const probed = await adapter.probeChannelModel('m1')

    expect(fetched).toEqual([candidate])
    expect(imported).toEqual([])
    expect(probed).toEqual(probe)
    expect(calls[0]?.input).toBe('/admin/channels/c1/upstream-fetch')
    expect(calls[1]?.input).toBe('/admin/channels/c1/upstream-import')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ candidates: [candidate] })
    expect(calls[2]?.input).toBe('/admin/channel-models/m1/probe')
  })

  test('失败按后端状态 / code 分类：503 归 unavailable，409 归 conflict，网络失败归 network', async () => {
    let requestIndex = 0
    const { fetchImpl } = fakeFetch(() => {
      requestIndex += 1
      if (requestIndex === 1) {
        return jsonResponse(503, { code: 'channeladmin.error', message: 'outbound unavailable' })
      }
      if (requestIndex === 2) {
        return jsonResponse(409, { code: 'channeladmin.conflict', message: 'stale order' })
      }
      throw new TypeError('network down')
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const unavailable = await adapter.fetchUpstreamModels('c1').catch((err) => err)
    expect(unavailable.kind).toBe('unavailable')
    expect(unavailable.status).toBe(503)

    const conflict = await adapter.reorderChannels(['c1']).catch((err) => err)
    expect(conflict.kind).toBe('conflict')
    expect(conflict.status).toBe(409)

    const network = await adapter.probeChannelModel('m1').catch((err) => err)
    expect(network.kind).toBe('network')
  })

  test('渠道 / 模型 CRUD 走各自写端点，回执 revision 来自服务端返回实体', async () => {
    const channel: AdminChannelDTO = {
      id: 'c1',
      scope: 'system',
      enabled: true,
      name: 'Primary',
      sort_order: 0,
      base_url: 'https://api.example.com',
      api_format: 'openai',
      concurrency_limit: 4,
      revision: 6,
      created_at: '2026-12-19T00:00:00Z',
      updated_at: '2026-12-19T00:00:00Z',
    }
    const model: AdminChannelModelDTO = {
      channel_id: 'c1',
      channel_name: 'Primary',
      channel_enabled: true,
      channel_model_id: 'm1',
      model_key: 'model-key',
      display_name: 'Model 1',
      provider_model_key: 'provider-model-key',
      channel_label: 'label',
      billing_mode: 'token',
      price_version: 1,
      price_currency: 'credits',
      capability_version: 1,
      capability: 'chat',
      protocol: 'openai',
      enabled: true,
      sort_order: 0,
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      price_configured: false,
      revision: 7,
      updated_at: '2026-12-19T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/admin/channels') return jsonResponse(201, channel)
      if (input === '/admin/channels/c1') return jsonResponse(200, channel)
      if (input === '/admin/channel-models') return jsonResponse(201, model)
      return jsonResponse(200, { status: 'deleted' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const createdChannel = await adapter.createChannel({
      name: 'Primary',
      sort_order: 0,
      base_url: 'https://api.example.com',
      api_format: 'openai',
      concurrency_limit: 4,
      enabled: true,
      proxy_url: '',
      models: [],
      api_key: 'sk',
      secret_key: '',
    })
    expect(createdChannel.revision).toBe(6)
    expect(calls[0]?.init.method).toBe('POST')

    const updatedChannel = await adapter.updateChannel('c1', {
      name: 'Primary',
      sort_order: 0,
      base_url: 'https://api.example.com',
      api_format: 'openai',
      concurrency_limit: 4,
      enabled: true,
      proxy_url: '',
      models: [],
      headers: { Authorization: 'Bearer x' },
      api_key: '',
      secret_key: '',
    })
    expect(updatedChannel.revision).toBe(6)
    expect(calls[1]?.init.method).toBe('PUT')
    expect(calls[1]?.input).toBe('/admin/channels/c1')

    await adapter.deleteChannel('c1')
    expect(calls[2]?.init.method).toBe('DELETE')
    expect(calls[2]?.input).toBe('/admin/channels/c1')

    const createdModel = await adapter.createChannelModel({
      channel_id: 'c1',
      model_key: 'model-key',
      provider_model_key: '',
      display_name: 'Model 1',
      channel_label: '',
      tags: [{ text: 'hot', color: 'red' }],
      description: '',
      sort_order: 0,
      icon: '',
      capability: 'chat',
      protocol: 'openai',
      billing_mode: '',
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      price_configured: false,
      capability_config: { version: 1 },
      enabled: true,
    })
    expect(createdModel.revision).toBe(7)
    expect(calls[3]?.init.method).toBe('POST')

    const updatedModel = await adapter.updateChannelModel('m1', {
      channel_id: 'c1',
      model_key: 'model-key',
      provider_model_key: '',
      display_name: 'Model 1',
      channel_label: '',
      tags: [{ text: 'hot', color: 'red' }],
      description: '',
      sort_order: 0,
      icon: '',
      capability: 'chat',
      protocol: 'openai',
      billing_mode: '',
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      price_configured: false,
      capability_config: { version: 1 },
      enabled: true,
    })
    expect(updatedModel.revision).toBe(7)
    expect(JSON.parse(String(calls[4]?.init.body))).toMatchObject({ id: 'm1' })

    await adapter.deleteChannelModel('m1')
    expect(calls[5]?.init.method).toBe('DELETE')
    expect(calls[5]?.input).toBe('/admin/channel-models/m1')
  })

  test('exportChannels 走 GET /admin/channels/export，ids 以逗号拼接', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { format: 'bashart.system-channels', version: 1, exported_at: '2026-12-21T00:00:00Z', channels: [] }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })
    const file = await adapter.exportChannels(['c1', 'c2'])
    expect(file.format).toBe('bashart.system-channels')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/channels/export?ids=c1%2Cc2')
  })

  test('exportChannels 无 ids 时不带查询串', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { format: 'bashart.system-channels', version: 1, exported_at: '2026-12-21T00:00:00Z', channels: [] }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })
    await adapter.exportChannels()
    expect(calls[0]?.input).toBe('/admin/channels/export')
  })

  test('importChannels 走 POST /admin/channels/import 回传信封', async () => {
    const result = { created_channels: ['legacy'], updated_channels: [], saved_models: 2, saved_tiers: 1, errors: [] }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, result))
    const adapter = createChannelAdminAdapter({ fetchImpl })
    const file = {
      format: 'yingce.system-channels', version: 1, exported_at: '2026-12-21T00:00:00Z',
      channels: [],
    }
    const got = await adapter.importChannels(file)
    expect(got).toEqual(result)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/channels/import')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual(file)
  })

  test('importChannels 分类化 400 错误为 invalid', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(400, { code: 'channeladmin.error', message: 'unaccepted format' }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })
    try {
      await adapter.importChannels({ format: 'evil', version: 1, exported_at: '', channels: [] })
      throw new Error('should have thrown')
    } catch (err) {
      expect((err as { kind: string }).kind).toBe('invalid')
    }
  })

  test('exportLogsCsv 不携带 page/page_size，保留筛选条件并返回 CSV Blob', async () => {
    const body = 'id,model\ncl-1,model-a\n'
    const { fetchImpl, calls } = fakeFetch(
      () =>
        new Response(body, {
          status: 200,
          headers: { 'Content-Type': 'text/csv; charset=utf-8' },
        }),
    )
    const adapter = createChannelAdminAdapter({ baseUrl: '/api', fetchImpl })

    const blob = await adapter.exportLogsCsv({
      page: 3,
      page_size: 5,
      model: 'model-a',
      status: 'succeeded',
    })

    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe(
      '/api/admin/api-logs/export.csv?model=model-a&status=succeeded',
    )
    expect(await blob.text()).toBe(body)
  })

  test('logMedia 读取日志媒体字节并保留 Content-Type；404 按现有分类抛错', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.includes('missing')) {
        return jsonResponse(404, { code: 'channeladmin.not_found', message: 'no media' })
      }
      return new Response(new Uint8Array([1, 2, 3]), {
        status: 200,
        headers: { 'Content-Type': 'image/png' },
      })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const blob = await adapter.logMedia('log-1')
    expect(blob).toBeInstanceOf(Blob)
    expect(blob.type).toBe('image/png')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/api-logs/log-1/media')

    const missing = await adapter.logMedia('missing').catch((err) => err)
    expect(missing.kind).toBe('not_found')
    expect(missing.status).toBe(404)
  })

  test('logAnalytics 走分析聚合端点，丢弃 page/page_size 并原样回传 DTO', async () => {
    const analytics = {
      from: '2026-11-22T00:00:00Z',
      to: '2026-12-22T00:00:00Z',
      kpi: {
        total: 10,
        succeeded: 8,
        failed: 2,
        success_rate: 0.8,
        avg_latency_ms: 120,
        p95_latency_ms: 320,
        unique_users: 3,
      },
      trend: [{ day: '2026-12-21', requests: 4, succeeded: 3, failed: 1, success_rate: 0.75, avg_latency_ms: 110 }],
      models: [{ model: 'm1', capability: 'image', requests: 10, succeeded: 8, failed: 2, success_rate: 0.8, unique_users: 3, avg_latency_ms: 120, p50_latency_ms: 90, p95_latency_ms: 310 }],
      users: [{ user_id: 'u1', requests: 5, succeeded: 4, failed: 1, success_rate: 0.8, last_seen_at: '2026-12-21T10:00:00Z', top_models: ['m1'], user_display_name: 'Alice' }],
      failures: [{ model: 'm1', capability: 'image', error_summary: 'boom', error_type: 'upstream_error', count: 2, last_seen_at: '2026-12-21T10:00:00Z' }],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, analytics))
    const adapter = createChannelAdminAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.logAnalytics({
      page: 3,
      page_size: 5,
      model: 'm1',
      status: 'succeeded',
    })

    expect(got).toEqual(analytics)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/api/admin/api-logs/analytics?model=m1&status=succeeded')
  })

  test('新增端点投递正确的方法、路径与请求体', async () => {
    const tier = {
      id: 't1',
      channel_model_id: 'm1',
      selector_key: 'default',
      selector: { resolution: '720p' },
      unit_price_microcredits: 100,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      cost_unit_price_microcredits: 0,
      cost_input_token_price_microcredits: 0,
      cost_output_token_price_microcredits: 0,
      cost_cached_token_price_microcredits: 0,
      cost_cache_write_token_price_microcredits: 0,
      cost_configured: false,
      reference_video_unit_price_microcredits: 0,
      reference_video_output_token_price_microcredits: 0,
      token_price_rules_enabled: false,
      token_price_rules: {},
      price_configured: true,
      enabled: true,
      price_version: 1,
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.startsWith('/admin/price-tiers?')) return jsonResponse(200, [tier])
      if (input.includes('/batch-')) return jsonResponse(200, { updated: 2 })
      if (input.endsWith('/models')) return jsonResponse(200, [])
      return jsonResponse(200, { id: 'c1', scope: 'system', enabled: true, name: 'Dup' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    await adapter.duplicateChannel('c1')
    await adapter.updateConcurrencyLimit('c1', 12)
    await adapter.listChannelModelsByChannel('c1')
    await adapter.listPriceTiers('m1')
    await adapter.savePriceTier(tier)
    await adapter.deletePriceTier('t1')
    await adapter.batchDeleteChannelModels(['m1', 'm2'])
    await adapter.batchRepriceChannelModels(['m1', 'm2'], { unit_price_microcredits: 200 })
    await adapter.batchUpdateChannelModelProtocol(['m1', 'm2'], 'openai')

    expect(calls.map((call) => [call.init.method, call.input])).toEqual([
      ['POST', '/admin/channels/c1/duplicate'],
      ['PUT', '/admin/channels/c1/concurrency'],
      ['GET', '/admin/channels/c1/models'],
      ['GET', '/admin/price-tiers?channel_model_id=m1'],
      ['POST', '/admin/price-tiers'],
      ['DELETE', '/admin/price-tiers/t1'],
      ['POST', '/admin/channel-models/batch-delete'],
      ['POST', '/admin/channel-models/batch-reprice'],
      ['POST', '/admin/channel-models/batch-protocol'],
    ])
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ limit: 12 })
    expect(JSON.parse(String(calls[7]?.init.body))).toEqual({
      ids: ['m1', 'm2'],
      unit_price_microcredits: 200,
    })
    expect(JSON.parse(String(calls[8]?.init.body))).toEqual({
      ids: ['m1', 'm2'],
      protocol: 'openai',
    })
  })

  test('recoverUrl 投递 URL 转存请求体并回传回执 DTO', async () => {
    const receipt = {
      log_id: 'log-1',
      task_id: 'task-1',
      order_id: 'order-1',
      status: 'replayed',
      replayed: true,
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.endsWith('/recover-url')) return jsonResponse(200, receipt)
      return jsonResponse(200, { status: 'ok' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.recoverUrl('log-1', {
      url: 'https://cdn.example.com/media/poster.png',
      provider_request_id: 'p1',
      decision: 'restore_charge',
      amount_microcredits: 120,
      reason: '上游媒体丢失，按 URL 转存',
      idempotency_key: 'idem-1',
    })

    expect(got).toEqual(receipt)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/api-logs/log-1/recover-url')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      url: 'https://cdn.example.com/media/poster.png',
      provider_request_id: 'p1',
      decision: 'restore_charge',
      amount_microcredits: 120,
      reason: '上游媒体丢失，按 URL 转存',
      idempotency_key: 'idem-1',
    })
  })

  test('recoverUrl waive 省略金额；503 归 unavailable', async () => {
    let requestIndex = 0
    const { fetchImpl, calls } = fakeFetch((input) => {
      requestIndex += 1
      if (input.endsWith('/recover-url') && requestIndex === 1) {
        return jsonResponse(200, {
          log_id: 'log-1',
          status: 'replayed',
          replayed: false,
        })
      }
      return jsonResponse(503, { code: 'channeladmin.unavailable', message: 'upstream down' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const waive = await adapter.recoverUrl('log-1', {
      url: 'https://cdn.example.com/media/poster.png',
      decision: 'waive',
      reason: '免款重排',
    })
    expect(waive).toEqual({ log_id: 'log-1', status: 'replayed', replayed: false })
    expect(calls[0]?.input).toBe('/admin/api-logs/log-1/recover-url')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      url: 'https://cdn.example.com/media/poster.png',
      decision: 'waive',
      reason: '免款重排',
    })

    const unavailable = await adapter.recoverUrl('log-1', {
      url: 'https://cdn.example.com/media/poster.png',
      decision: 'waive',
      reason: '免款重排',
    }).catch((err) => err)
    expect(unavailable.kind).toBe('unavailable')
    expect(unavailable.status).toBe(503)
  })

  test('recoverUrl 400 错误分类为 invalid', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(400, { code: 'channeladmin.invalid_request', message: 'bad url' }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const err = await adapter
      .recoverUrl('log-1', { url: 'ftp://x', decision: 'waive', reason: 'r' })
      .catch((e) => e)
    expect(err.kind).toBe('invalid')
    expect(err.status).toBe(400)
  })

  test('新增写端点失败时保留分类化错误，不返回假成功', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(400, { code: 'channeladmin.error', message: 'invalid ids' }),
    )
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const err = await adapter.batchDeleteChannelModels(['missing']).catch((e) => e)
    expect(err.kind).toBe('invalid')
    expect(err.status).toBe(400)
    expect(err.code).toBe('channeladmin.error')
    expect(err.message).toBe('invalid ids')
  })

  test('queryUpstreamTask 携带可选决策 / 金额 / 原因 / 幂等键并回传结果 DTO', async () => {
    const result = {
      task_id: 'task-1',
      order_id: 'order-1',
      provider_request_id: 'p1',
      status: 'succeeded',
      provider_status: 'succeeded',
      recovered: true,
      replayed: false,
      resource: { id: 'asset-1', kind: 'image', role: 'poster', name: 'poster.png' },
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.endsWith('/query-task')) return jsonResponse(200, result)
      return jsonResponse(200, { status: 'ok' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.queryUpstreamTask('log-1', {
      provider_request_id: 'p1',
      decision: 'restore_charge',
      amount_microcredits: 120,
      reason: '退款订单按决策恢复',
      idempotency_key: 'idem-1',
    })

    expect(got).toEqual(result)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/api-logs/log-1/query-task')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      provider_request_id: 'p1',
      decision: 'restore_charge',
      amount_microcredits: 120,
      reason: '退款订单按决策恢复',
      idempotency_key: 'idem-1',
    })
  })

  test('queryUpstreamTask 空输入下发空 body；上游 processing 结果原样回传', async () => {
    const processing = {
      task_id: 'task-1',
      status: 'failed',
      provider_status: 'processing',
      recovered: false,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, processing))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.queryUpstreamTask('log-1', undefined)

    expect(got).toEqual(processing)
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({})
  })

  test('queryUpstreamTaskBatch 投递 items 并回传逐条回执（部分成功）', async () => {
    const batch: CallLogQueryUpstreamBatchResultDTO = {
      items: [
        {
          log_id: 'log-1',
          task_id: 'task-1',
          result: {
            status: 'succeeded',
            provider_status: 'succeeded',
            recovered: true,
          },
        },
        { log_id: 'log-2', error: 'call_log_no_task' },
      ],
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, batch))
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const got = await adapter.queryUpstreamTaskBatch({
      items: [
        { log_id: 'log-1', decision: 'waive', reason: '免款重排' },
        { log_id: 'log-2' },
      ],
    })

    expect(got).toEqual(batch)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/api-logs/query-task-batch')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      items: [
        { log_id: 'log-1', decision: 'waive', reason: '免款重排' },
        { log_id: 'log-2' },
      ],
    })
  })

  test('queryUpstreamTask 失败按状态分类：400 invalid / 404 not_found / 409 conflict / 503 unavailable', async () => {
    let requestIndex = 0
    const { fetchImpl } = fakeFetch(() => {
      requestIndex += 1
      if (requestIndex === 1) return jsonResponse(400, { code: 'channeladmin.invalid_request', message: 'decision required' })
      if (requestIndex === 2) return jsonResponse(404, { code: 'channeladmin.not_found', message: 'no log' })
      if (requestIndex === 3) return jsonResponse(409, { code: 'channeladmin.conflict', message: 'state conflict' })
      return jsonResponse(503, { code: 'channeladmin.unavailable', message: 'upstream down' })
    })
    const adapter = createChannelAdminAdapter({ fetchImpl })

    const invalid = await adapter.queryUpstreamTask('log-1', {}).catch((e) => e)
    expect(invalid.kind).toBe('invalid')
    expect(invalid.status).toBe(400)

    const missing = await adapter.queryUpstreamTask('log-1', {}).catch((e) => e)
    expect(missing.kind).toBe('not_found')
    expect(missing.status).toBe(404)

    const conflict = await adapter.queryUpstreamTask('log-1', {}).catch((e) => e)
    expect(conflict.kind).toBe('conflict')
    expect(conflict.status).toBe(409)

    const unavailable = await adapter.queryUpstreamTask('log-1', {}).catch((e) => e)
    expect(unavailable.kind).toBe('unavailable')
    expect(unavailable.status).toBe(503)
  })
})
