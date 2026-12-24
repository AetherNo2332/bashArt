/**
 * 资源管理行的纯投影视图（N5 / N7）。
 *
 * 行事实来自 admin 适配器投影的 AdminRow；显示名 / 对象键 / 媒体尺寸等字段
 * 在适配器补齐前由本模块安全回退为空串 / 0，前端不编造事实。就绪门控见 `isResourceReady`。
 */

import type { AdminRow } from './types'
import { isResourceReady } from './storage-validation'

/** 资源管理行视图。 */
export interface ResourceRowView {
  id: string
  userId: string
  /** 目录端口读时投影的显示名；缺失为空串（不回落编造）。 */
  userName: string
  kind: string
  objectKey: string
  width: number
  height: number
  durationMillis: number
  status: string
  ready: boolean
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function asNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

/** AdminRow → 资源行视图；新增列键缺失时回退空值，不臆造。 */
export function viewResourceRow(row: AdminRow): ResourceRowView {
  const status = asString(row.status)
  return {
    id: asString(row.id),
    userId: asString(row.user),
    userName: asString(row.userName),
    kind: asString(row.kind),
    objectKey: asString(row.objectKey),
    width: asNumber(row.width),
    height: asNumber(row.height),
    durationMillis: asNumber(row.durationMillis),
    status,
    ready: isResourceReady(row),
  }
}
