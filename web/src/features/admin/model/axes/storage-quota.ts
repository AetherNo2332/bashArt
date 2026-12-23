/**
 * 轴：用户存储额度。
 *
 * 归属：storagequota 能力包（用量、有效额度、账本、发放与撤销）。
 *
 * 归属判定：额度账本是 storagequota 唯一所有的账本；发放与撤销是它的写轴，用量读轴是它的投影。
 *
 * 可用性表达：用量读轴未接通或失败返回 StorageQuotaUnavailable（null），不当作空账本。
 *
 * 失败语义：写轴 AdminWriteResult（分类化 kind）。
 */

import type {
  AdminStorageGrantDraft,
  AdminStorageOverviewView,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 存储配额轴的「未接通 / 读取失败」值：null（不当作空账本）。 */
export type StorageQuotaUnavailable = null

/** 用户存储额度轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface StorageQuotaPorts {
  getUserStorageOverview(userId: string): Promise<AdminStorageOverviewView | StorageQuotaUnavailable>
  issueUserStorageGrant(userId: string, draft: AdminStorageGrantDraft): Promise<AdminWriteResult>
  revokeUserStorageGrant(userId: string, grantId: string, reason: string): Promise<AdminWriteResult>
}
