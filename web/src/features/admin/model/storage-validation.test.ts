import { describe, expect, test } from 'bun:test'
import {
  BATCH_DELETE_LIMIT,
  clampBatchSelection,
  isResourceReady,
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
  test('local 不要求 endpoint，公网 / CDN 根 URL 非法时报错', () => {
    expect(validateStorageDraft(draft(), BASELINE)).toEqual({})
    expect(validateStorageDraft(draft({ publicBaseURL: 'not a url' }), BASELINE).publicBaseURL).toBe('invalid_url')
    expect(validateStorageDraft(draft({ publicBaseURL: 'https://cdn.example.com/path' }), BASELINE).publicBaseURL).toBe('invalid_url')
    expect(validateStorageDraft(draft({ cdnBaseURL: 'https://cdn.example.com' }), BASELINE).cdnBaseURL).toBeUndefined()
  })

  test('远端驱动 endpoint 必填且需为 URL', () => {
    const remote = { driver: 'aliyun' } as const
    expect(validateStorageDraft(draft(remote), BASELINE).endpoint).toBe('empty')
    expect(validateStorageDraft(draft({ ...remote, endpoint: 'oss' }), BASELINE).endpoint).toBe('invalid_endpoint')
    expect(validateStorageDraft(draft({ ...remote, endpoint: 'https://oss.example.com' }), BASELINE).endpoint).toBeUndefined()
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
