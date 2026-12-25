/**
 * 轴：资产运行策略（assets.policy）。
 *
 * 归属：assets 能力包（对象存储传输超时、浏览器 / 提供商签名 URL 有效期、非 seekable
 * 上传缓冲上限、错误体保留上限、回收站保留天数）。
 *
 * 归属判定：这些叶子是本能力包对象存储运行时的唯一限额真源；存储资源目录 / 卸载作业 /
 * 用户 OSS 设置属于其它 assets 轴，与本轴分开。
 *
 * 可用性表达：策略读轴未接通或失败返回 AssetsPolicyUnavailable（null），不当作默认策略。
 *
 * 失败语义：保存 / 恢复默认返回 AdminWriteResult（revision 冲突以 kind='conflict' 表达）。
 */

import type { AdminAssetsPolicy, AdminAssetsPolicySnapshot } from '../types'
import type { AdminWriteResult } from './shared'

/** 策略轴的「未接通 / 读取失败」值：null（不当作空策略）。 */
export type AssetsPolicyUnavailable = null

/** 资产运行策略轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AssetsPolicyPorts {
  getAssetsPolicy(): Promise<AdminAssetsPolicySnapshot | AssetsPolicyUnavailable>
  saveAssetsPolicy(policy: AdminAssetsPolicy, expectedRevision: number): Promise<AdminWriteResult>
  resetAssetsPolicy(expectedRevision: number): Promise<AdminWriteResult>
}
