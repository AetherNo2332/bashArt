import { describe, expect, test } from 'bun:test'
import {
  BADGE_STYLE_NONE,
  BADGE_STYLE_SVIP,
  BADGE_STYLE_VIP,
  bpsToRatioDecimal,
  creditsToMicro,
  groupChannelWarning,
  microToCredits,
  normalizeBadgeStyle,
  parseOverrideRows,
  ratioDecimalToBps,
  serializeOverrideRows,
} from './group-pricing'

describe('group-pricing：徽章样式词表归一', () => {
  test('登记值原样保留；未登记 / 空值回落 none', () => {
    expect(normalizeBadgeStyle('vip')).toBe(BADGE_STYLE_VIP)
    expect(normalizeBadgeStyle('svip')).toBe(BADGE_STYLE_SVIP)
    expect(normalizeBadgeStyle('')).toBe(BADGE_STYLE_NONE)
    expect(normalizeBadgeStyle('solid')).toBe(BADGE_STYLE_NONE)
  })
})

describe('group-pricing：单位换算', () => {
  test('倍率小数 ↔ bps：100% = 10000，四舍五入', () => {
    expect(ratioDecimalToBps(1.2)).toBe(12000)
    expect(bpsToRatioDecimal(12000)).toBe(1.2)
    expect(ratioDecimalToBps(1.0001)).toBe(10001)
  })

  test('积分 ↔ microcredits：1 积分 = 1e6 micro', () => {
    expect(creditsToMicro(7)).toBe(7_000_000)
    expect(microToCredits(7_000_000)).toBe(7)
    expect(creditsToMicro(0.000002)).toBe(2)
  })
})

describe('group-pricing：覆盖行解析 / 序列化', () => {
  test('空数组回落空行；非数组 / 含未知键或旧 camelCase 键 fail-closed 返回 null', () => {
    expect(parseOverrideRows([])).toEqual([])
    expect(parseOverrideRows([{ model_key: 'video-x' }])).toEqual([
      { modelKey: 'video-x', ratioBasisPoints: 0, pointsPerUsdMicro: 0, pointsPerCnyMicro: 0 },
    ])
    expect(parseOverrideRows([{ modelKey: 'video-x' }])).toBeNull()
    expect(parseOverrideRows({ model_key: 'x' })).toBeNull()
    expect(parseOverrideRows(undefined)).toBeNull()
  })

  test('记录字段缺省回落 0，模型标识 trim', () => {
    expect(parseOverrideRows([{ model_key: '  video-x  ' }])).toEqual([
      { modelKey: 'video-x', ratioBasisPoints: 0, pointsPerUsdMicro: 0, pointsPerCnyMicro: 0 },
    ])
  })

  test('序列化丢弃空模型标识行，空列表落 []', () => {
    expect(
      serializeOverrideRows([
        { modelKey: 'video-x', ratioBasisPoints: 20000, pointsPerUsdMicro: 0, pointsPerCnyMicro: 0 },
        { modelKey: '', ratioBasisPoints: 0, pointsPerUsdMicro: 0, pointsPerCnyMicro: 0 },
      ]),
    ).toEqual([{ model_key: 'video-x', ratio_basis_points: 20000, points_per_usd_microcredits: 0, points_per_cny_microcredits: 0 }])
    expect(serializeOverrideRows([{ modelKey: '', ratioBasisPoints: 0, pointsPerUsdMicro: 0, pointsPerCnyMicro: 0 }])).toEqual([])
  })
})

describe('group-pricing：渠道授权告警', () => {
  test('全渠道开启不告警；关闭且未勾选渠道告警', () => {
    expect(groupChannelWarning(true, [])).toBe(false)
    expect(groupChannelWarning(false, ['ch-1'])).toBe(false)
    expect(groupChannelWarning(false, [])).toBe(true)
  })
})
