/**
 * 轴：平台存储配置与容量统计。
 *
 * 归属：policysettings 侧的平台存储配置 + assets 侧容量统计。
 *
 * 归属判定：平台存储的掩码配置、CAS 写与自检是一份连接配置事实；容量统计是同一份配置下的容量投影。
 *
 * 可用性表达：配置 / 自检 / 统计读轴未接通返回 PlatformStorageUnavailable（null），不当作「没有配置」。
 *
 * 失败语义：写轴 AdminWriteResult（冲突以 kind 表达）。
 */

import type {
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
  AdminStorageProbe,
  AdminStorageResourceStats,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 平台存储轴的「未接通 / 读取失败」值：null（不当作空配置）。 */
export type PlatformStorageUnavailable = null

/** 平台存储配置与容量统计轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface PlatformStoragePorts {
  getPlatformStorageConfig(): Promise<AdminPlatformStorageConfig | PlatformStorageUnavailable>
  savePlatformStorageConfig(draft: AdminPlatformStorageDraft, expectedRevision: number): Promise<AdminWriteResult>
  testPlatformStorageConfig(draft: AdminPlatformStorageDraft): Promise<AdminPlatformStorageProbe | PlatformStorageUnavailable>
  testStorageConnection(): Promise<AdminStorageProbe | PlatformStorageUnavailable>
  storageStats(): Promise<AdminStorageResourceStats | PlatformStorageUnavailable>
}
