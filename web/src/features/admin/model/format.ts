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
