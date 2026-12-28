import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createPolicySettingsAdapter, type PolicySettingsAdapter } from './adapter'
import {
  SITE_APPEARANCE_SHAPE,
  policyShapeToRow,
  policyShapeToValue,
} from './policy'
import { publicChangelogReleases, type PolicySettingsError, type PolicySettingsErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): PolicySettingsAdapter {
  return createPolicySettingsAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/policysettings adapter', () => {
  test('get 读取一条设置，snake_case wire 映射为端口类型', async () => {
    const wire = {
      key: 'storage.system',
      value: { bucket: 'bashart', endpoint: 's3.example.com', cdn_base_url: 'https://cdn.example.com' },
      updated_by: 'admin',
      created_at: '2026-12-18T00:00:00Z',
      updated_at: '2026-12-18T01:00:00Z',
      revision: 3,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.get('storage.system')
    expect(got).toEqual({
      key: 'storage.system',
      value: wire.value,
      updatedBy: 'admin',
      createdAt: '2026-12-18T00:00:00Z',
      updatedAt: '2026-12-18T01:00:00Z',
      revision: 3,
    })
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/admin/settings?key=storage.system')
  })

  test('get 404 / missing 归一为 null（未设置是数据，不是失败）', async () => {
    const missing = fakeFetch(() => jsonResponse(404, { code: 'policysettings.missing', message: 'm' }))
    const missingAdapter = makeAdapter(missing.fetchImpl)
    await expect(missingAdapter.get('storage.system')).resolves.toBeNull()

    const plain404 = fakeFetch(() => new Response(null, { status: 404 }))
    const plainAdapter = makeAdapter(plain404.fetchImpl)
    await expect(plainAdapter.get('storage.system')).resolves.toBeNull()
  })

  test('set 以原始 JSON 值 PUT，携带 expected_revision，返回新 revision', async () => {
    const value = { bucket: 'bashart', endpoint: 's3.example.com', cdn_base_url: '' }
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { status: 'stored', key: 'storage.system', revision: 4 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.set('storage.system', value, 3)
    expect(got).toEqual({ key: 'storage.system', revision: 4 })
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.input).toBe('/admin/settings/storage.system?expected_revision=3')
    expect(calls[0]?.init.body).toBe(JSON.stringify(value))
  })

  test('set 不传 expectedRevision 时不带 query 参数', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { status: 'stored', key: 'storage.system', revision: 1 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await adapter.set('storage.system', { bucket: 'x' })
    expect(calls[0]?.input).toBe('/admin/settings/storage.system')
  })

  test('冲突 / 禁止 / 不可用分别分类，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, PolicySettingsErrorCode]> = [
      [409, 'policysettings.conflict', 'conflict'],
      [403, 'policysettings.forbidden', 'forbidden'],
      [503, 'policysettings.unavailable', 'unavailable'],
      [400, 'policysettings.value', 'invalid'],
      [405, 'policysettings.method', 'method'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.get('storage.system')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<PolicySettingsError>)
    }
  })

  test('公开读轴不再有 /public/welcome：欢迎门禁只来自 /features', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { configured: true, features: { welcomeEnabled: true } }),
    )
    const adapter = makeAdapter(fetchImpl)
    // 独立门禁端口已删除；/features 投影是唯一公开读轴。
    expect('welcomeEnabled' in adapter).toBe(false)
    const projection = await adapter.getFeatures()
    expect(projection.features.welcomeEnabled).toBe(true)
    expect(calls.map((call) => call.input)).toEqual(['/features'])
  })

  test('getPublicAppearance 投影 snake_case 外观 wire；失败 / 缺行返回安全空外观', async () => {
    const wire = {
      brand_name: 'Demo',
      login_title: '欢迎登录',
      login_description: '演示站点',
      login_video: 'media://login.mp4',
      login_poster: 'media://poster.jpg',
      login_autoplay: true,
      seo_title: 'Demo SEO',
      seo_description: '演示描述',
      seo_keywords: 'demo,art',
      footer_copyright: '© 2026 Demo',
      icp_enabled: true,
      icp_number: '沪ICP备123456号',
      purchase_link: 'https://example.com/buy',
      updates: {
        enabled: true,
        current_version: 'v1.0.0',
        releases: [
          {
            id: 'r1',
            version: 'v1.0.0',
            title: '首次发布',
            date: '2026-12-20',
            blocks: [
              { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
              { id: 'b2', type: 'image', text: '', media_url: 'media://a.jpg', caption: '图', layout: 'half' },
            ],
          },
        ],
      },
    }
    const okFetch = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(okFetch.fetchImpl)

    await expect(adapter.getPublicAppearance()).resolves.toEqual({
      brandName: 'Demo',
      loginTitle: '欢迎登录',
      loginDescription: '演示站点',
      logoLight: '',
      logoDark: '',
      loginVideo: 'media://login.mp4',
      loginPoster: 'media://poster.jpg',
      loginAutoplay: true,
      seoTitle: 'Demo SEO',
      seoDescription: '演示描述',
      seoKeywords: 'demo,art',
      footerCopyright: '© 2026 Demo',
      icpEnabled: true,
      icpNumber: '沪ICP备123456号',
      purchaseLink: 'https://example.com/buy',
      updates: {
        enabled: true,
        currentVersion: 'v1.0.0',
        releases: [
          {
            id: 'r1',
            version: 'v1.0.0',
            title: '首次发布',
            date: '2026-12-20',
            blocks: [
              { id: 'b1', type: 'text', text: '更新内容', mediaUrl: '', caption: '', layout: 'full' },
              { id: 'b2', type: 'image', text: '', mediaUrl: 'media://a.jpg', caption: '图', layout: 'half' },
            ],
          },
        ],
      },
    })
    expect(okFetch.calls[0]?.input).toBe('/public/appearance')

    const brokenFetch = fakeFetch(() => {
      throw new Error('network down')
    })
    const broken = await makeAdapter(brokenFetch.fetchImpl).getPublicAppearance()
    expect(broken).toMatchObject({ brandName: '', loginTitle: '', footerCopyright: '', loginAutoplay: false })

    const failedFetch = fakeFetch(() => jsonResponse(503, { code: 'policysettings.unavailable', message: 'm' }))
    const failed = await makeAdapter(failedFetch.fetchImpl).getPublicAppearance()
    expect(failed.brandName).toBe('')
    expect(failed.icpEnabled).toBe(false)
  })

  test('getFeatures 投影开关；缺省 / 非布尔按 false，失败返回 configured=false 全关闭', async () => {
    const wire = {
      configured: true,
      features: {
        welcomeEnabled: true,
        creditsEnabled: true,
        taskCenterEnabled: true,
        pluginCenterEnabled: true,
        frontendModelsEnabled: true,
        customChannelsEnabled: false,
        shortDramaEnabled: true,
        notABoolean: 'yes',
      },
    }
    const okFetch = fakeFetch(() => jsonResponse(200, wire))
    const projection = await makeAdapter(okFetch.fetchImpl).getFeatures()
    expect(projection.configured).toBe(true)
    expect(projection.features).toMatchObject({
      welcomeEnabled: true,
      creditsEnabled: true,
      taskCenterEnabled: true,
      pluginCenterEnabled: true,
      frontendModelsEnabled: true,
      customChannelsEnabled: false,
      shortDramaEnabled: true,
      systemPluginsVisibleToUsers: false,
      ecommerceEnabled: false,
    })
    expect(okFetch.calls[0]?.input).toBe('/features')

    const brokenFetch = fakeFetch(() => {
      throw new Error('network down')
    })
    const failed = await makeAdapter(brokenFetch.fetchImpl).getFeatures()
    expect(failed).toEqual({
      configured: false,
      features: {
        welcomeEnabled: false,
        creditsEnabled: false,
        customChannelsEnabled: false,
        frontendModelsEnabled: false,
        taskCenterEnabled: false,
        pluginCenterEnabled: false,
        systemPluginsVisibleToUsers: false,
        inspirationSourcesVisible: false,
        timelineTranscriptionEnabled: false,
        shortDramaEnabled: false,
        imageWorkbenchEnabled: false,
        videoWorkbenchEnabled: false,
        ecommerceEnabled: false,
        ecommerceVideoEnabled: false,
      },
    })
  })

  test('AbortSignal 透传；credentials include；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        key: 'k',
        value: null,
        updated_by: '',
        created_at: '',
        updated_at: '',
        revision: 1,
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.get('k', controller.signal)
    expect(calls[0]?.input).toBe('/api/admin/settings?key=k')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('drawingEngine 读取公开引擎轴；未知值 / 坏值 / 请求失败均 fail-closed 回退 excalidraw', async () => {
    const tldrawFetch = fakeFetch(() => jsonResponse(200, { default_engine: 'tldraw' }))
    const tldrawAdapter = makeAdapter(tldrawFetch.fetchImpl)
    await expect(tldrawAdapter.drawingEngine()).resolves.toBe('tldraw')
    expect(tldrawFetch.calls[0]?.input).toBe('/public/drawing-engine')

    const unknownFetch = fakeFetch(() => jsonResponse(200, { default_engine: 'figma' }))
    await expect(makeAdapter(unknownFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')

    const brokenFetch = fakeFetch(() => {
      throw new Error('network down')
    })
    await expect(makeAdapter(brokenFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')

    const failedFetch = fakeFetch(() => jsonResponse(503, { code: 'policysettings.unavailable', message: 'm' }))
    await expect(makeAdapter(failedFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')
  })

  test('getConfig 读 masked 平台存储配置，snake_case wire 映射为 camelCase 投影', async () => {
    const wire = {
      driver: 'aliyun',
      bucket: 'bashart',
      endpoint: 'oss-cn.example.com',
      region: 'cn-hangzhou',
      path_prefix: 'media/',
      public_base_url: 'https://pub.example.com',
      cdn_base_url: 'https://cdn.example.com',
      cdn_auth_mode: 'public',
      require_cdn: true,
      allow_private_proxy: false,
      path_style: false,
      s3_preset: 'aws',
      has_access_key_secret: true,
      has_session_token: false,
      tested_digest: 'digest-1',
      tested_at: '2026-12-22T00:00:00Z',
      revision: 7,
      updated_by: 'admin',
      updated_at: '2026-12-22T01:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.getConfig()
    expect(got).toEqual({
      driver: 'aliyun',
      bucket: 'bashart',
      endpoint: 'oss-cn.example.com',
      region: 'cn-hangzhou',
      pathPrefix: 'media/',
      publicBaseURL: 'https://pub.example.com',
      cdnBaseURL: 'https://cdn.example.com',
      cdnAuthMode: 'public',
      requireCDN: true,
      allowPrivateProxy: false,
      pathStyle: false,
      s3Preset: 'aws',
      hasAccessKeySecret: true,
      hasSessionToken: false,
      testedDigest: 'digest-1',
      testedAt: '2026-12-22T00:00:00Z',
      revision: 7,
      updatedBy: 'admin',
      updatedAt: '2026-12-22T01:00:00Z',
    })
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/admin/settings/storage')
  })

  test('saveConfig 以草稿 snake_case 体 PUT，携带 expected_revision，回投 masked 投影；409 分类冲突', async () => {
    const draft = {
      driver: 's3',
      bucket: 'r2-bucket',
      endpoint: 'https://r2.example.com',
      region: '',
      pathPrefix: 'assets/',
      publicBaseURL: '',
      cdnBaseURL: '',
      cdnAuthMode: 'qiniu',
      requireCDN: false,
      allowPrivateProxy: true,
      pathStyle: true,
      s3Preset: 'r2',
      accessKeyID: 'ak-id',
      accessKeySecret: 'ak-secret',
      sessionToken: '',
    }
    const stored = {
      driver: 's3',
      bucket: 'r2-bucket',
      endpoint: 'https://r2.example.com',
      region: '',
      path_prefix: 'assets/',
      public_base_url: '',
      cdn_base_url: '',
      cdn_auth_mode: 'qiniu',
      require_cdn: false,
      allow_private_proxy: true,
      path_style: true,
      s3_preset: 'r2',
      has_access_key_secret: true,
      has_session_token: false,
      tested_digest: '',
      tested_at: '',
      revision: 8,
      updated_by: 'admin',
      updated_at: '2026-12-22T02:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, stored))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.saveConfig(draft, 7)
    expect(got.revision).toBe(8)
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.input).toBe('/admin/settings/storage?expected_revision=7')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({
        driver: 's3',
        bucket: 'r2-bucket',
        endpoint: 'https://r2.example.com',
        region: '',
        path_prefix: 'assets/',
        public_base_url: '',
        cdn_base_url: '',
        cdn_auth_mode: 'qiniu',
        require_cdn: false,
        allow_private_proxy: true,
        path_style: true,
        s3_preset: 'r2',
        access_key_id: 'ak-id',
        access_key_secret: 'ak-secret',
        session_token: '',
      }),
    )

    const conflictFetch = fakeFetch(() => jsonResponse(409, { code: 'policysettings.conflict', message: 'stale' }))
    await expect(makeAdapter(conflictFetch.fetchImpl).saveConfig(draft, 7)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
    })
  })

  test('testConfig 草稿自检 POST 到 /test，结论 verdict 映射；skipped 原因原样保留', async () => {
    const draft = {
      driver: 'local',
      bucket: '',
      endpoint: '',
      region: '',
      pathPrefix: '',
      publicBaseURL: '',
      cdnBaseURL: '',
      cdnAuthMode: '',
      requireCDN: false,
      allowPrivateProxy: false,
      pathStyle: false,
      s3Preset: '',
      accessKeyID: '',
      accessKeySecret: '',
      sessionToken: '',
    }
    const verdict = {
      ok: true,
      reason: 'skipped',
      message: '本地驱动跳过远端往返',
      digest: '',
      bytes: 0,
      tested_at: '2026-12-22T03:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, verdict))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.testConfig(draft)
    expect(got).toEqual({
      ok: true,
      reason: 'skipped',
      message: '本地驱动跳过远端往返',
      digest: '',
      bytes: 0,
      testedAt: '2026-12-22T03:00:00Z',
    })
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/settings/storage/test')
  })

  test('site_appearance 形状读写保留 updates 子结构对象；缺省时不下发', () => {
    const raw = {
      brand_name: 'Demo',
      updates: {
        enabled: true,
        current_version: 'v1',
        releases: [
          {
            id: 'r1',
            version: 'v1',
            title: 't',
            date: '',
            blocks: [
              { id: 'b1', type: 'text', text: 'x', media_url: '', caption: '', layout: '' },
            ],
          },
        ],
      },
    }
    const row = policyShapeToRow(SITE_APPEARANCE_SHAPE, raw, 1)
    expect(row['updates']).toEqual(raw.updates)
    const value = policyShapeToValue(SITE_APPEARANCE_SHAPE, row) as Record<string, unknown>
    expect(value['updates']).toEqual(raw.updates)

    const rowEmpty = policyShapeToRow(SITE_APPEARANCE_SHAPE, {}, 1)
    expect(rowEmpty['updates']).toBeNull()
    const valueEmpty = policyShapeToValue(SITE_APPEARANCE_SHAPE, rowEmpty) as Record<string, unknown>
    expect('updates' in valueEmpty).toBe(false)
  })

  test('publicChangelogReleases 仅在开启展示时按序返回发布；关闭态隐藏', () => {
    const appearance = {
      brandName: '',
      updates: {
        enabled: true,
        currentVersion: 'v1',
        releases: [
          { id: 'r1', version: 'v1', title: 'A', date: '', blocks: [] },
          { id: 'r2', version: 'v2', title: 'B', date: '', blocks: [] },
        ],
      },
    } as unknown as Parameters<typeof publicChangelogReleases>[0]
    expect(publicChangelogReleases(appearance).map((release) => release.id)).toEqual(['r1', 'r2'])

    const disabled = { ...appearance, updates: { ...appearance.updates, enabled: false } }
    expect(publicChangelogReleases(disabled)).toEqual([])
  })
})
