/**
 * 分组定价 / 模型覆盖编辑纯函数（U9–U12）。
 *
 * 单位口径（与后端 `logicalmodel` 一致，不下沉第二份换算）：
 * - 倍率基点：bps，10000 = 100%；上限 `MAX_GROUP_RATIO_BPS = 100 * 10000`。
 * - 兑换积分：microcredits，1_000_000 micro = 1 积分。
 * - 表单录入走小数 / 积分展示值，提交时 ×10000 / ×1e6 换算；展示 ÷10000 / ÷1e6。
 *
 * 覆盖行 wire 键名为后端 snake_case（`model_key` / `ratio_basis_points` /
 * `points_per_usd_microcredits` / `points_per_cny_microcredits`）；解析对未知键（含
 * camelCase 旧键）与错类型 fail-closed，返回 `null` 交视图报错，不静默丢弃。
 */

import type { GroupOverrideWire } from '@/capabilities/logicalmodel'

export const MAX_GROUP_RATIO_BPS = 100 * 10_000
export const CREDIT_SCALE = 1_000_000

export const BADGE_STYLE_NONE = 'none'
export const BADGE_STYLE_VIP = 'vip'
export const BADGE_STYLE_SVIP = 'svip'
export const BADGE_STYLE_VALUES = [BADGE_STYLE_NONE, BADGE_STYLE_VIP, BADGE_STYLE_SVIP] as const

/** 分组模型覆盖行（admin 域 camelCase；适配器翻译成 wire）。 */
export interface GroupOverrideRow {
  modelKey: string
  /** 倍率基点（10000 = 100%）。 */
  ratioBasisPoints: number
  /** 每美元积分 microcredits。 */
  pointsPerUsdMicro: number
  /** 每人民币积分 microcredits。 */
  pointsPerCnyMicro: number
}

/** 徽章样式词表归一：未登记值回落 `none`（none 不渲染徽章）。 */
export function normalizeBadgeStyle(raw: string): string {
  return (BADGE_STYLE_VALUES as readonly string[]).includes(raw) ? raw : BADGE_STYLE_NONE
}

export function ratioDecimalToBps(decimal: number): number {
  return Math.round(decimal * 10_000)
}

export function bpsToRatioDecimal(bps: number): number {
  return bps / 10_000
}

export function creditsToMicro(credits: number): number {
  return Math.round(credits * CREDIT_SCALE)
}

export function microToCredits(micro: number): number {
  return micro / CREDIT_SCALE
}

const OVERRIDE_WIRE_KEYS = new Set([
  'model_key',
  'ratio_basis_points',
  'points_per_usd_microcredits',
  'points_per_cny_microcredits',
])

function optionalNumber(record: Record<string, unknown>, key: string): number | null {
  const value = record[key]
  if (value === undefined) return 0
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

/**
 * 解析分组行携带的覆盖数组（`GroupOverrideWire[]`）：
 * 非数组 / 条目非对象 / 含未知键（含 camelCase 旧键）/ 字段类型不符 → `null`（交视图报错）。
 * 缺省数值字段回落 0，不抛错。
 */
export function parseOverrideRows(value: unknown): GroupOverrideRow[] | null {
  if (!Array.isArray(value)) return null
  const rows: Array<GroupOverrideRow | null> = value.map((item) => {
    if (typeof item !== 'object' || item === null || Array.isArray(item)) return null
    const record = item as Record<string, unknown>
    if (Object.keys(record).some((key) => !OVERRIDE_WIRE_KEYS.has(key))) return null
    if (typeof record.model_key !== 'string') return null
    const ratioBasisPoints = optionalNumber(record, 'ratio_basis_points')
    const pointsPerUsdMicro = optionalNumber(record, 'points_per_usd_microcredits')
    const pointsPerCnyMicro = optionalNumber(record, 'points_per_cny_microcredits')
    if (ratioBasisPoints === null || pointsPerUsdMicro === null || pointsPerCnyMicro === null) return null
    return {
      modelKey: record.model_key.trim(),
      ratioBasisPoints,
      pointsPerUsdMicro,
      pointsPerCnyMicro,
    }
  })
  if (rows.some((row) => row === null)) return null
  return rows as GroupOverrideRow[]
}

/** 覆盖行 → wire 数组：空模型标识的行丢弃；空列表落 `[]`。 */
export function serializeOverrideRows(rows: GroupOverrideRow[]): GroupOverrideWire[] {
  return rows
    .filter((row) => row.modelKey !== '')
    .map((row) => ({
      model_key: row.modelKey,
      ratio_basis_points: row.ratioBasisPoints,
      points_per_usd_microcredits: row.pointsPerUsdMicro,
      points_per_cny_microcredits: row.pointsPerCnyMicro,
    }))
}

/** 分组关闭全渠道且未勾选任何渠道时，提示「将无可用模型」。 */
export function groupChannelWarning(allChannels: boolean, selectedChannels: string[]): boolean {
  return !allChannels && selectedChannels.length === 0
}
