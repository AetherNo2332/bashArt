import type { AdminStorageResourceQuery } from './ports'
import type { AdminStorageResourceSort, AdminStorageResourceState } from './types'

/**
 * 存储资源面板的筛选表单态 → `AdminStorageResourceQuery`（纯函数）。
 *
 * 面板控件保存原始字符串（Select 值域含空串表示“未筛选”）；这里统一去掉首尾空白、
 * 把空串转为 `undefined`（不下发），状态 / 排序只在非空时转成白名单联合值。
 * 用户 / 项目 / 画布 / scope 的合法性（缺一半 / 越界 / 冲突）由后端裁决，这里不重写规则。
 */
export interface StorageResourceFilterDraft {
  keyword: string
  /** 自由文本账号检索（wire `user_query`）。 */
  userQuery: string
  kind: string
  location: string
  state: string
  sort: string
  userId: string
  projectId: string
  canvasId: string
  scopeType: string
  scopeId: string
  provider: string
  bucket: string
  status: string
  page: number
  pageSize: number
}

export function buildStorageResourceQuery(
  draft: StorageResourceFilterDraft,
): AdminStorageResourceQuery {
  return {
    keyword: draft.keyword.trim() || undefined,
    userQuery: draft.userQuery.trim() || undefined,
    kind: draft.kind || undefined,
    location: draft.location || undefined,
    state: draft.state === '' ? undefined : (draft.state as AdminStorageResourceState),
    sort: draft.sort === '' ? undefined : (draft.sort as AdminStorageResourceSort),
    userId: draft.userId.trim() || undefined,
    projectId: draft.projectId.trim() || undefined,
    canvasId: draft.canvasId.trim() || undefined,
    scopeType: draft.scopeType.trim() || undefined,
    scopeId: draft.scopeId.trim() || undefined,
    provider: draft.provider.trim() || undefined,
    bucket: draft.bucket.trim() || undefined,
    status: draft.status === '' ? undefined : draft.status,
    page: draft.page,
    pageSize: draft.pageSize,
  }
}

/** scope_type 与 scope_id 必须成对出现（后端 400 约束的前置提示）。 */
export function scopeFilterIncomplete(scopeType: string, scopeId: string): boolean {
  return (scopeType.trim() === '') !== (scopeId.trim() === '')
}
