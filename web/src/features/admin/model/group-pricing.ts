/**
 * 分组定价 / 模型覆盖编辑纯函数（U9–U12）。
 *
 * 单位口径（与后端 `logicalmodel` 一致，不下沉第二份换算）：
 * - 倍率基点：bps，10000 = 100%；上限 `MAX_GROUP_RATIO_BPS = 100 * 10000`。
 * - 兑换积分：microcredits，1_000_000 micro = 1 积分。
 * - 表单录入走小数 / 积分展示值，提交时 ×10000 / ×1e6 换算；展示 ÷10000 / ÷1e6。
 *
 * 覆盖行 wire 键名当前与后端 camelCase 对齐（`modelKey` / `ratioBasisPoints` /
 * `pointsPerUsdMicrocredits` / `pointsPerCnyMicrocredits`）；snake_case 统一由
 * logicalmodel 专项会话协调后端后，再随适配器一起改名。
 */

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

function toNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

/**
 * 解析覆盖 JSON：空串 / 空白 → 空数组；非法 JSON 或非数组 → `null`（交视图报错）。
 * 记录里缺字段回落 0，不抛错。
 */
export function parseOverrideRows(json: string): GroupOverrideRow[] | null {
  const raw = json.trim()
  if (raw === '') return []
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return null
  }
  if (!Array.isArray(parsed)) return null
  const rows: Array<GroupOverrideRow | null> = parsed.map((item) => {
    if (typeof item !== 'object' || item === null) return null
    const record = item as Record<string, unknown>
    return {
      modelKey: typeof record.modelKey === 'string' ? record.modelKey.trim() : '',
      ratioBasisPoints: toNumber(record.ratioBasisPoints),
      pointsPerUsdMicro: toNumber(record.pointsPerUsdMicrocredits),
      pointsPerCnyMicro: toNumber(record.pointsPerCnyMicrocredits),
    }
  })
  if (rows.some((row) => row === null)) return null
  return rows as GroupOverrideRow[]
}

/** 序列化覆盖行：空模型标识的行丢弃；空列表落 `[]`。 */
export function serializeOverrideRows(rows: GroupOverrideRow[]): string {
  const kept = rows
    .filter((row) => row.modelKey !== '')
    .map((row) => ({
      modelKey: row.modelKey,
      ratioBasisPoints: row.ratioBasisPoints,
      pointsPerUsdMicrocredits: row.pointsPerUsdMicro,
      pointsPerCnyMicrocredits: row.pointsPerCnyMicro,
    }))
  return JSON.stringify(kept)
}

/** 分组关闭全渠道且未勾选任何渠道时，提示「将无可用模型」。 */
export function groupChannelWarning(allChannels: boolean, selectedChannels: string[]): boolean {
  return !allChannels && selectedChannels.length === 0
}
