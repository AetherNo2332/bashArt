import { describe, expect, test } from 'bun:test'
import {
  BATCH_DELETE_LIMIT,
  clampBatchSelection,
  isResourceReady,
  resetDraftForDriver,
  sessionTokenVisible,
  validateStorageDraft,
  volcenginePathStyleLocked,
} from './storage-validation'
import type { AdminPlatformStorageConfig, AdminPlatformStorageDraft } from './types'

const BASELINE: AdminPlatformStorageConfig = {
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
  hasAccessKeySecret: false,
  hasSessionToken: false,
  testedDigest: '',
  testedAt: '',
  revision: 0,
  updatedBy: '',
  updatedAt: '',
}

function draft(overrides: Partial<AdminPlatformStorageDraft> = {}): AdminPlatformStorageDraft {
  return {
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
    ...overrides,
  }
}

describe('平台存储草稿校验', () => {
  test('local 要求公开访问地址；公网 / CDN 根 URL 非法时报错', () => {
    expect(validateStorageDraft(draft(), BASELINE).publicBaseURL).toBe('empty')
    const local = draft({ publicBaseURL: 'https://cdn.example.com' })
    expect(validateStorageDraft(local, BASELINE)).toEqual({})
    expect(validateStorageDraft(draft({ publicBaseURL: 'not a url' }), BASELINE).publicBaseURL).toBe('invalid_url')
    expect(validateStorageDraft(draft({ publicBaseURL: 'https://cdn.example.com/path' }), BASELINE).publicBaseURL).toBe('invalid_url')
    expect(validateStorageDraft(draft({ cdnBaseURL: 'https://cdn.example.com' }), BASELINE).cdnBaseURL).toBeUndefined()
  })

  test('远端驱动存储桶 + endpoint 必填，endpoint 需为 URL', () => {
    const remote = { driver: 'aliyun' } as const
    expect(validateStorageDraft(draft(remote), BASELINE).bucket).toBe('empty')
    expect(validateStorageDraft(draft(remote), BASELINE).endpoint).toBe('empty')
    expect(validateStorageDraft(draft({ ...remote, endpoint: 'oss' }), BASELINE).endpoint).toBe('invalid_endpoint')
    expect(
      validateStorageDraft(
        draft({ ...remote, bucket: 'my-bucket', endpoint: 'https://oss.example.com' }),
        BASELINE,
      ).endpoint,
    ).toBeUndefined()
  })

  test('s3 地域必填；volcengine 地域或 endpoint 二选一必填', () => {
    const s3 = { driver: 's3', bucket: 'b', endpoint: 'https://s3.example.com' }
    expect(validateStorageDraft(draft(s3), BASELINE).region).toBe('empty')
    expect(validateStorageDraft(draft({ ...s3, region: 'us-east-1' }), BASELINE).region).toBeUndefined()

    const volc = { driver: 'volcengine', bucket: 'b' }
    expect(validateStorageDraft(draft(volc), BASELINE).region).toBe('empty')
    expect(validateStorageDraft(draft({ ...volc, region: 'cn-beijing' }), BASELINE).region).toBeUndefined()
    expect(
      validateStorageDraft(draft({ ...volc, endpoint: 'https://tos-cn-beijing.example.com' }), BASELINE).region,
    ).toBeUndefined()
  })

  test('全新远端配置 AKID 必填；既有凭证留空保留', () => {
    const remote = { driver: 'qiniu' } as const
    expect(validateStorageDraft(draft(remote), BASELINE).accessKeyID).toBe('akid_required')
    const withSecret: AdminPlatformStorageConfig = { ...BASELINE, hasAccessKeySecret: true }
    expect(validateStorageDraft(draft(remote), withSecret).accessKeyID).toBeUndefined()
  })

  test('volcengine 锁定 Path Style 为 false', () => {
    expect(volcenginePathStyleLocked('volcengine')).toBe(true)
    expect(validateStorageDraft(draft({ driver: 'volcengine', pathStyle: true }), BASELINE).pathStyle).toBe('path_style_locked')
    expect(validateStorageDraft(draft({ driver: 'volcengine', pathStyle: false }), BASELINE).pathStyle).toBeUndefined()
  })

  test('sessionToken 仅后端保留令牌的远端驱动显示', () => {
    expect(sessionTokenVisible('local')).toBe(false)
    expect(sessionTokenVisible('volcengine')).toBe(false)
    expect(sessionTokenVisible('aliyun')).toBe(true)
    expect(sessionTokenVisible('s3')).toBe(true)
  })

  test('切换驱动重置联动字段；同驱动不变', () => {
    const current = draft({
      driver: 'aliyun',
      bucket: 'b1',
      region: 'cn-hangzhou',
      endpoint: 'https://oss.example.com',
      cdnBaseURL: 'https://cdn.example.com',
      accessKeyID: 'ak',
      sessionToken: 'tok',
      pathPrefix: 'assets/',
    })
    const next = resetDraftForDriver(current, 's3')
    expect(next.driver).toBe('s3')
    expect(next.bucket).toBe('')
    expect(next.region).toBe('')
    expect(next.endpoint).toBe('')
    expect(next.cdnBaseURL).toBe('')
    expect(next.accessKeyID).toBe('')
    expect(next.sessionToken).toBe('')
    expect(next.pathPrefix).toBe('assets/')
    expect(resetDraftForDriver(current, 'aliyun')).toEqual(current)
  })
})

describe('批量删除上限与就绪门控', () => {
  test('不超上限原样保留，超上限截断到 100', () => {
    const under = Array.from({ length: BATCH_DELETE_LIMIT }, (_, i) => `r${i}`)
    expect(clampBatchSelection(under).truncated).toBe(false)
    const over = Array.from({ length: BATCH_DELETE_LIMIT + 1 }, (_, i) => `r${i}`)
    const result = clampBatchSelection(over)
    expect(result.truncated).toBe(true)
    expect(result.ids).toHaveLength(BATCH_DELETE_LIMIT)
  })

  test('仅 ready 资源通过预览 / 下载门控', () => {
    expect(isResourceReady({ status: 'ready' })).toBe(true)
    expect(isResourceReady({ status: 'uploading' })).toBe(false)
    expect(isResourceReady({})).toBe(false)
  })
})
