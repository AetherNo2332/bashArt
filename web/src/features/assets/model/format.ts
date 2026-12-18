import type { AssetFacts, QuotaStatus } from './types'

/** 方舟素材 ID 校验：`^asset-...`（侦察 §2.B 表单口径）。 */
const ARK_ASSET_ID_PATTERN = /^asset-.+/

export function validateArkAssetId(value: string): boolean {
  return ARK_ASSET_ID_PATTERN.test(value.trim())
}

/** 字节可读格式：B / KB / MB / GB。 */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value.toFixed(value >= 100 ? 0 : 1)} ${units[unit]}`
}

/** 配额占用百分比 0–100；配额未知返回 0。 */
export function quotaPercent(quota: QuotaStatus): number {
  if (!quota.known || quota.grantedBytes <= 0) return 0
  const ratio = (quota.usedBytes / quota.grantedBytes) * 100
  return Math.min(100, Math.max(0, Math.round(ratio)))
}

/** 规格 facts → 可读行（空值跳过），供档案抽屉展示。 */
export function factsSummary(facts: AssetFacts): string[] {
  const lines: string[] = []
  if (facts.width !== null && facts.height !== null) {
    lines.push(`${facts.width} × ${facts.height}`)
  }
  if (facts.durationMillis !== null) {
    const seconds = facts.durationMillis / 1000
    lines.push(`${seconds.toFixed(1)} s`)
  }
  if (facts.sizeBytes !== null) lines.push(formatBytes(facts.sizeBytes))
  if (facts.container !== null) lines.push(facts.container)
  if (facts.codec !== null) lines.push(facts.codec)
  return lines
}
