import { describe, expect, test } from 'bun:test'
import {
  createAccountCapabilityPorts,
  type AccountOssCapability,
} from './account-capability-ports'
import { createUnavailableAccountPorts } from '@/features/account'

const settingsView = {
  config: {
    provider: 'aliyun',
    enabled: true,
    bucket: 'assets-bucket',
    endpoint: 'oss-cn-shanghai.aliyuncs.com',
    region: 'cn-shanghai',
    path_prefix: 'gen/',
    public_base_url: 'https://pub.example.com',
    cdn_base_url: 'https://cdn.example.com',
    s3_preset: 'custom',
    path_style: false,
    credential_configured: true,
    location_id: 'loc-1',
    version: 3,
    created_at: '2026-12-20T01:00:00Z',
    tested_at: '2026-12-26T02:00:00Z',
    tested_digest: 'digest-abc',
  },
  history: [
    {
      version: 2,
      provider: 'tencent',
      enabled: false,
      location_id: 'loc-2',
      created_at: '2026-12-10T01:00:00Z',
    },
  ],
  allow_user_s3: true,
}

const probeResult = {
  ok: true,
  message: '',
  reason: 'ok',
  tested_at: '2026-12-26T02:00:00Z',
  digest: 'digest-abc',
}

function makePorts(assets: AccountOssCapability) {
  return createAccountCapabilityPorts(
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    assets,
    createUnavailableAccountPorts(),
    {},
  )
}

describe('用户 OSS 读轴 → account 域端口翻译', () => {
  test('getUserOSS 投影配置最近测试时间 / 摘要与修订历史', async () => {
    const ports = makePorts({ getSettings: async () => settingsView })
    const settings = await ports.getUserOSS()
    expect(settings).toEqual({
      config: {
        provider: 'aliyun',
        enabled: true,
        bucket: 'assets-bucket',
        endpoint: 'oss-cn-shanghai.aliyuncs.com',
        region: 'cn-shanghai',
        pathPrefix: 'gen/',
        publicBaseURL: 'https://pub.example.com',
        cdnBaseURL: 'https://cdn.example.com',
        s3Preset: 'custom',
        pathStyle: false,
        credentialConfigured: true,
        locationID: 'loc-1',
        version: 3,
        createdAt: '2026-12-20T01:00:00Z',
        testedAt: '2026-12-26T02:00:00Z',
        testedDigest: 'digest-abc',
      },
      history: [
        {
          version: 2,
          provider: 'tencent',
          enabled: false,
          locationID: 'loc-2',
          createdAt: '2026-12-10T01:00:00Z',
        },
      ],
      allowUserS3: true,
    })
  })

  test('testUserOSS 自检结论投影 testedAt 与 digest', async () => {
    const ports = makePorts({ testConnection: async () => probeResult })
    const probe = await ports.testUserOSS()
    expect(probe).toEqual({
      ok: true,
      message: '',
      reason: 'ok',
      testedAt: '2026-12-26T02:00:00Z',
      digest: 'digest-abc',
    })
  })

  test('未测过的零值字段投影为空串，不造假时间 / 摘要', async () => {
    const emptySettings = {
      config: {
        provider: 'aliyun',
        enabled: false,
        bucket: '',
        endpoint: '',
        region: '',
        path_prefix: '',
        public_base_url: '',
        cdn_base_url: '',
        s3_preset: '',
        path_style: false,
        credential_configured: false,
        location_id: '',
        version: 0,
        created_at: '',
        tested_at: '',
        tested_digest: '',
      },
      history: [],
      allow_user_s3: false,
    }
    const ports = makePorts({
      getSettings: async () => emptySettings,
      testConnection: async () => ({
        ok: false,
        message: '',
        reason: 'skipped',
        tested_at: '',
        digest: '',
      }),
    })
    const settings = await ports.getUserOSS()
    expect(settings?.config?.testedAt).toBe('')
    expect(settings?.config?.testedDigest).toBe('')
    expect(settings?.allowUserS3).toBe(false)
    expect(await ports.testUserOSS()).toEqual({
      ok: false,
      message: '',
      reason: 'skipped',
      testedAt: '',
      digest: '',
    })
  })

  test('OSS 轴未接通：读面落空态，自检返回 null', async () => {
    const ports = makePorts({})
    await expect(ports.getUserOSS()).resolves.toBeNull()
    await expect(ports.testUserOSS()).resolves.toBeNull()
  })
})
