import { createBrowserLocalKvPort } from '@/foundation/storage/browser-storage'
import type { LocalKvPort } from '@/foundation/storage/ports'

/**
 * 用户目录列可见性设置：白名单列 key + localStorage 持久化（经 foundation KV 端口）。
 *
 * 读写均带异常兜底：存储不可用 / 内容损坏时回退默认列集合，不阻塞列表渲染；
 * 持久化只保留白名单内的列 key，避免旧版本残留或注入字段污染视图。
 */
export const USER_COLUMN_KEYS = [
  'name',
  'role',
  'promoter',
  'status',
  'provider',
  'group',
  'email',
  'time',
  'availableMicrocredits',
  'reservedMicrocredits',
] as const

export type UserColumnKey = (typeof USER_COLUMN_KEYS)[number]

export const USER_COLUMN_STORAGE_KEY = 'bashcanvas:admin:users:columns'

/** 默认全部展示，包含推广人标记列。 */
export const DEFAULT_USER_COLUMNS: readonly UserColumnKey[] = USER_COLUMN_KEYS

const WHITELIST: ReadonlySet<string> = new Set<string>(USER_COLUMN_KEYS)

function isUserColumnKey(value: unknown): value is UserColumnKey {
  return typeof value === 'string' && WHITELIST.has(value)
}

export function readUserColumnSettings(
  kv: LocalKvPort = createBrowserLocalKvPort(),
): Set<UserColumnKey> {
  try {
    const raw = kv.get(USER_COLUMN_STORAGE_KEY)
    if (raw === null) return new Set(DEFAULT_USER_COLUMNS)
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set(DEFAULT_USER_COLUMNS)
    return new Set(parsed.filter(isUserColumnKey))
  } catch {
    return new Set(DEFAULT_USER_COLUMNS)
  }
}

export function writeUserColumnSettings(
  visible: ReadonlySet<UserColumnKey>,
  kv: LocalKvPort = createBrowserLocalKvPort(),
): void {
  try {
    const whitelisted = USER_COLUMN_KEYS.filter((key) => visible.has(key))
    kv.set(USER_COLUMN_STORAGE_KEY, JSON.stringify(whitelisted))
  } catch {
    // 存储写入失败：本次列设置仅保留在当前会话状态，不阻塞列表。
  }
}
