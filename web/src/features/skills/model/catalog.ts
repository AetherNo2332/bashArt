/**
 * 目录展示派生（纯函数）：计数压缩格式化、分类名归一。
 * 文案一律走 messages；本文件不持有译文。
 */

/** 计数压缩：<1000 原样；千 / 百万档保留一位小数（侦察 §4.A：formatSkillCount compact）。 */
export function formatCompactCount(count: number): string {
  if (!Number.isFinite(count) || count < 0) return '0'
  if (count < 1000) return String(count)
  if (count < 1_000_000) return `${trimZero(count / 1000)}k`
  return `${trimZero(count / 1_000_000)}m`
}

function trimZero(value: number): string {
  const rounded = Math.round(value * 10) / 10
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)
}

/** 分类名归一：去首尾空白、折叠内部空白；空串返回 null。 */
export function normalizeCategory(name: string): string | null {
  const normalized = name.trim().replace(/\s+/g, ' ')
  return normalized === '' ? null : normalized
}

/** 分类清单去重排序（空分类不计）。 */
export function uniqueCategories(names: readonly string[]): string[] {
  const set = new Set<string>()
  for (const name of names) {
    const normalized = normalizeCategory(name)
    if (normalized !== null) set.add(normalized)
  }
  return [...set].sort((a, b) => a.localeCompare(b))
}
