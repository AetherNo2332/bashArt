/**
 * 平台存储配置 / 资源面板的纯校验与门控（S8 / N7）。
 *
 * 口径对齐后端 policysettings 存储校验：
 * - local `public_base_url` 必填；aliyun/tencent/qiniu bucket + endpoint 必填；
 *   s3 region + endpoint 必填；volcengine region 或 endpoint 必填；
 *   endpoint 合法 http(s)；`cdn_base_url` / `public_base_url` 根 URL；
 *   全新 remote 配置 AKID 显式非空；volcengine 保存强制 `path_style=false`；
 *   tencent endpoint 不自动推导（显式填写）。
 * 前端只做提交前形状预检，后端分类化失败如实附带；不在此重算配额 / 权限 / 账本规则。
 */

import type { AdminPlatformStorageConfig, AdminPlatformStorageDraft } from './types'

/** 平台存储驱动词表（对齐后端 `policy.Driver*`；与面板选项同源）。 */
export const STORAGE_DRIVERS = ['local', 'aliyun', 'tencent', 'qiniu', 'volcengine', 's3'] as const

/** 批量删除上限（N7；后端 `DeleteResourcesAsAdmin` size ≤100 fail-closed）。 */
export const BATCH_DELETE_LIMIT = 100

/** 资源就绪状态（后端 `ResourceStatusReady`）。 */
export const RESOURCE_STATUS_READY = 'ready'

/** 本地驱动：无上游对象存储，只服务本地卷。 */
const DRIVER_LOCAL = 'local'
/** S3 兼容驱动：region 与 endpoint 均必填。 */
const DRIVER_S3 = 's3'
/** 火山引擎 TOS：region 或 endpoint 二选一必填。 */
const DRIVER_VOLCENGINE = 'volcengine'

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
    'bucket' | 'region' | 'endpoint' | 'publicBaseURL' | 'cdnBaseURL' | 'accessKeyID' | 'pathStyle',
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
  return driver === DRIVER_VOLCENGINE
}

/** 本地 / volcengine 不落 session token（后端合并时丢弃）：表单按驱动条件显隐。 */
export function sessionTokenVisible(driver: string): boolean {
  return driver !== DRIVER_LOCAL && driver !== DRIVER_VOLCENGINE
}

/**
 * 切换驱动时重置与原厂商绑定的联动草稿字段。
 * 对齐后端归档 / 恢复语义：换驱动不沿用旧厂商的 region / endpoint / bucket / CDN 与临时令牌；
 * 凭证留空仍表示保留既有密封凭证。`pathPrefix` 为站点级前缀，不随驱动切换清空。
 */
export function resetDraftForDriver(draft: AdminPlatformStorageDraft, nextDriver: string): AdminPlatformStorageDraft {
  if (nextDriver === draft.driver) return draft
  return {
    ...draft,
    driver: nextDriver,
    bucket: '',
    region: '',
    endpoint: '',
    cdnBaseURL: '',
    cdnAuthMode: '',
    requireCDN: false,
    allowPrivateProxy: false,
    s3Preset: '',
    pathStyle: false,
    accessKeyID: '',
    accessKeySecret: '',
    sessionToken: '',
  }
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

  if (draft.driver === DRIVER_LOCAL) {
    if (draft.publicBaseURL.trim() === '') errors.publicBaseURL = 'empty'
  } else {
    if (draft.bucket.trim() === '') errors.bucket = 'empty'

    if (draft.endpoint.trim() === '') {
      errors.endpoint = 'empty'
    } else if (!isEndpointUrl(draft.endpoint.trim())) {
      errors.endpoint = 'invalid_endpoint'
    }

    if (draft.driver === DRIVER_S3 && draft.region.trim() === '') {
      errors.region = 'empty'
    }
    if (
      draft.driver === DRIVER_VOLCENGINE &&
      draft.region.trim() === '' &&
      draft.endpoint.trim() === ''
    ) {
      errors.region = 'empty'
    }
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
