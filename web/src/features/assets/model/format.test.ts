import { describe, expect, test } from 'bun:test'
import { factsSummary, formatBytes, quotaPercent, validateArkAssetId } from './format'
import { unknownQuota } from './types'

describe('字节格式化', () => {
  test('B / KB / MB / GB 阶梯', () => {
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(2048)).toBe('2.0 KB')
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB')
    expect(formatBytes(3 * 1024 * 1024 * 1024)).toBe('3.0 GB')
  })

  test('空值返回占位符', () => {
    expect(formatBytes(null)).toBe('—')
    expect(formatBytes(undefined)).toBe('—')
  })
})

describe('配额口径', () => {
  test('未知配额占用为 0', () => {
    expect(quotaPercent(unknownQuota())).toBe(0)
  })

  test('占用百分比夹在 0–100', () => {
    expect(quotaPercent({ ...unknownQuota(), known: true, usedBytes: 25, grantedBytes: 100 })).toBe(25)
    expect(quotaPercent({ ...unknownQuota(), known: true, usedBytes: 150, grantedBytes: 100 })).toBe(100)
    expect(quotaPercent({ ...unknownQuota(), known: true, usedBytes: 10, grantedBytes: 0 })).toBe(0)
  })
})

describe('方舟素材 ID 校验', () => {
  test('`^asset-...` 放行，其余拒绝', () => {
    expect(validateArkAssetId('asset-12345')).toBe(true)
    expect(validateArkAssetId(' asset-abc ')).toBe(true)
    expect(validateArkAssetId('ark-123')).toBe(false)
    expect(validateArkAssetId('')).toBe(false)
  })
})

describe('规格 facts 汇总', () => {
  test('有值成行，空值跳过', () => {
    expect(
      factsSummary({ width: 1920, height: 1080, durationMillis: 6000, sizeBytes: 2048, container: 'mp4', codec: null }),
    ).toEqual(['1920 × 1080', '6.0 s', '2.0 KB', 'mp4'])
    expect(factsSummary({ width: null, height: null, durationMillis: null, sizeBytes: null, container: null, codec: null })).toEqual([])
  })
})
