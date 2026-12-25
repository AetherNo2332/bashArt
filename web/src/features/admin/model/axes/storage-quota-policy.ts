/**
 * 轴：存储配额策略。
 *
 * 归属：storagequota 能力包（默认基础容量、计划档位、用户覆盖、上传限制与 CAS 写）。
 *
 * 归属判定：配额策略文档是存储配额唯一的容量规则真源；用户发放账本属于 storage-quota 轴，与本轴分开。
 *
 * 可用性表达：策略读轴未接通或失败返回 StorageQuotaPolicyUnavailable（null），不当作默认策略。
 *
 * 失败语义：保存 / 恢复默认返回 AdminWriteResult（冲突以 kind='conflict' 表达）。
 */

import type {
  AdminStorageQuotaPolicy,
  AdminStorageQuotaPolicySnapshot,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 策略轴的「未接通 / 读取失败」值：null（不当作空策略）。 */
export type StorageQuotaPolicyUnavailable = null

/** 存储配额策略轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface StorageQuotaPolicyPorts {
  getStorageQuotaPolicy(): Promise<AdminStorageQuotaPolicySnapshot | StorageQuotaPolicyUnavailable>
  saveStorageQuotaPolicy(
    policy: AdminStorageQuotaPolicy,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  resetStorageQuotaPolicy(expectedRevision: number): Promise<AdminWriteResult>
}
