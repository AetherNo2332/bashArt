/**
 * 平台存储配置 / 资源面板的纯校验与门控（S8 / N7）。
 *
 * 口径对齐后端 policysettings 存储校验：
 * - local `public_base_url` 合法 URL；aliyun/tencent/qiniu endpoint 合法；
 *   `cdn_base_url` / `public_base_url` 根 URL；全新 remote 配置 AKID 显式非空；
 *   volcengine 保存强制 `path_style=false`；tencent endpoint 不自动推导（显式填写）。
 * 前端只做提交前形状预检，后端分类化失败如实附带；不在此重算配额 / 权限 / 账本规则。
 */

import type { AdminPlatformStorageConfig, AdminPlatformStorageDraft } from './types'

/** 平台存储驱动词表（对齐后端 `policy.Driver*`；与面板选项同源）。 */
export const STORAGE_DRIVERS = ['local', 'aliyun', 'tencent', 'qiniu', 'volcengine', 's3'] as const

/** 批量删除上限（N7；后端 `DeleteResourcesAsAdmin` size ≤100 fail-closed）。 */
export const BATCH_DELETE_LIMIT = 100

/** 资源就绪状态（后端 `ResourceStatusReady`）。 */
export const RESOURCE_STATUS_READY = 'ready'

/** 存储草稿字段错误码。 */
export type StorageFieldError =
  | 'empty'
  | 'invalid_url'
  | 'invalid_endpoint'
  | 'akid_required'
  | 'path_style_locked'

/** 存储草稿校验结果：字段 key → 错误码；空对象表示通过。 */
export type StorageDraftErrors = Partial<
  Record<
    'endpoint' | 'publicBaseURL' | 'cdnBaseURL' | 'accessKeyID' | 'pathStyle',
    StorageFieldError
  >
>

/** 非本地驱动集合（需要 endpoint / 凭证的远端放置）。 */
const REMOTE_DRIVERS: ReadonlySet<string> = new Set(['aliyun', 'tencent', 'qiniu', 'volcengine', 's3'])

/** 根 URL：可解析为 http(s)，且路径仅为 `/`（无子路径 / 凭证 / 端口外私有形态由后端兜底）。 */
function isRootHttpUrl(raw: string): boolean {
  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return false
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false
  if (parsed.username !== '' || parsed.password !== '') return false
  return parsed.pathname === '/' || parsed.pathname === ''
}

/** endpoint：合法 http(s) URL（可带子路径）。 */
function isEndpointUrl(raw: string): boolean {
  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return false
  }
  return parsed.protocol === 'http:' || parsed.protocol === 'https:'
}

/** volcengine 驱动锁定 Path Style 为 false（S8：保存强制 `path_style=false`，前端不提供开启入口）。 */
export function volcenginePathStyleLocked(driver: string): boolean {
  return driver === 'volcengine'
}

/**
 * 校验平台存储草稿。`baseline` 为既有 masked 配置（凭证留空表示保留既有密封凭证）。
 * 全新远端配置（基线无既有凭证）且 AKID 留空时判 `akid_required`。
 */
export function validateStorageDraft(
  draft: AdminPlatformStorageDraft,
  baseline: AdminPlatformStorageConfig,
): StorageDraftErrors {
  const errors: StorageDraftErrors = {}
  const isRemote = REMOTE_DRIVERS.has(draft.driver)

  if (isRemote && draft.endpoint.trim() === '') {
    errors.endpoint = 'empty'
  } else if (isRemote && !isEndpointUrl(draft.endpoint.trim())) {
    errors.endpoint = 'invalid_endpoint'
  }

  if (draft.publicBaseURL.trim() !== '' && !isRootHttpUrl(draft.publicBaseURL.trim())) {
    errors.publicBaseURL = 'invalid_url'
  }
  if (draft.cdnBaseURL.trim() !== '' && !isRootHttpUrl(draft.cdnBaseURL.trim())) {
    errors.cdnBaseURL = 'invalid_url'
  }

  if (
    isRemote &&
    !baseline.hasAccessKeySecret &&
    draft.accessKeyID.trim() === ''
  ) {
    errors.accessKeyID = 'akid_required'
  }

  if (volcenginePathStyleLocked(draft.driver) && draft.pathStyle) {
    errors.pathStyle = 'path_style_locked'
  }

  return errors
}

/**
 * 批量选择截断：超过上限的部分丢弃，返回保留的 ID 列表与是否被截断（N7 前端截断 + 提示）。
 */
export function clampBatchSelection(ids: readonly string[]): { ids: string[]; truncated: boolean } {
  if (ids.length <= BATCH_DELETE_LIMIT) return { ids: [...ids], truncated: false }
  return { ids: ids.slice(0, BATCH_DELETE_LIMIT), truncated: true }
}

/** 资源行是否就绪（预览 / 下载仅 ready 可用，N7）。行状态取 AdminRow 的 `status` 键。 */
export function isResourceReady(row: { status?: unknown }): boolean {
  return row.status === RESOURCE_STATUS_READY
}
