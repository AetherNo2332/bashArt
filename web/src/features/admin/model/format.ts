/**
 * admin 域纯展示格式化辅助。不 import React / services / 兄弟层（G3）。
 */

/** 把字节数格式化为可读大小；空值占位为 `—`。 */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index += 1
  }
  return `${value.toFixed(1)} ${units[index]}`
}

/** 后端零值时间（Go `time.Time{}`）。 */
const ZERO_TIME = '0001-01-01T00:00:00Z'

/** RFC3339 时间是否未设置（空串或后端零值）。 */
export function isZeroTime(value: string): boolean {
  return value === '' || value === ZERO_TIME
}

/** 把 RFC3339 时间格式化为本地日期时间；空值 / 零值 / 不可解析占位为 `—`。 */
export function formatStorageDate(value: string): string {
  if (isZeroTime(value)) return '—'
  const time = Date.parse(value)
  if (Number.isNaN(time)) return '—'
  return new Date(time).toLocaleString(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** 时长（毫秒）→ `m:ss` / `Ns`；零 / 非法值占位为 `—`。 */
export function formatDurationMillis(durationMillis: number): string {
  if (!Number.isFinite(durationMillis) || durationMillis <= 0) return '—'
  const totalSeconds = Math.round(durationMillis / 1000)
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return minutes > 0 ? `${minutes}:${String(seconds).padStart(2, '0')}` : `${seconds}s`
}

/** UA 粗分类：只按关键字识别常见终端族，未命中回退原值（裁剪到截断长度）。 */
const UA_CLIENT_RULES: ReadonlyArray<[RegExp, string]> = [
  [/Android/i, 'Android'],
  [/iPhone|iPad|iPod/i, 'iOS'],
  [/Windows NT/i, 'Windows'],
  [/Mac OS X/i, 'macOS'],
  [/Linux/i, 'Linux'],
  [/Chrome\/\d+/i, 'Chrome'],
  [/Safari\/\d+/i, 'Safari'],
  [/Firefox\/\d+/i, 'Firefox'],
]

/**
 * 把原始 UA 粗分为短设备 / 浏览器标签；空值占位为 `—`。
 * 纯函数：只做关键字匹配，不访问 navigator / 浏览器 API，不做版本解析。
 */
export function summarizeUserAgent(ua: string | null | undefined): string {
  const raw = (ua ?? '').trim()
  if (raw === '') return '—'
  for (const [pattern, label] of UA_CLIENT_RULES) {
    if (pattern.test(raw)) return label
  }
  return raw.length > 24 ? `${raw.slice(0, 24)}…` : raw
}

/**
 * 把秒数格式化为「Xd Xh Xm Xs」；零按 `0s` 展示，负值 / 非法值占位为 `—`。
 * 只做单位换算，不推断进程健康。
 */
export function formatUptime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '—'
  const total = Math.floor(seconds)
  if (total === 0) return '0s'
  const days = Math.floor(total / 86400)
  const hours = Math.floor((total % 86400) / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const rest = total % 60
  const parts: string[] = []
  if (days > 0) parts.push(`${days}d`)
  if (hours > 0) parts.push(`${hours}h`)
  if (minutes > 0) parts.push(`${minutes}m`)
  if (rest > 0) parts.push(`${rest}s`)
  return parts.join(' ')
}
