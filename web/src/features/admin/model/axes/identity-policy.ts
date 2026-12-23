/**
 * 轴：身份运行策略（identity.policy）。
 *
 * 归属：identity 能力包（注册频率、邮件验证码频率、按 IP / 按账号的登录频率）。
 *
 * 归属判定：策略文档是身份侧频控唯一的限额真源；用户目录 / 登录日志属于其它 identity 轴，与本轴分开。
 *
 * 可用性表达：策略读轴未接通或失败返回 IdentityPolicyUnavailable（null），不当作默认策略。
 *
 * 失败语义：保存 / 恢复默认返回 AdminWriteResult（冲突以 kind='conflict' 表达）。
 */

import type { AdminIdentityPolicy, AdminIdentityPolicySnapshot } from '../types'
import type { AdminWriteResult } from './shared'

/** 策略轴的「未接通 / 读取失败」值：null（不当作空策略）。 */
export type IdentityPolicyUnavailable = null

/** 身份运行策略轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface IdentityPolicyPorts {
  getIdentityPolicy(): Promise<AdminIdentityPolicySnapshot | IdentityPolicyUnavailable>
  saveIdentityPolicy(policy: AdminIdentityPolicy, expectedRevision: number): Promise<AdminWriteResult>
  resetIdentityPolicy(expectedRevision: number): Promise<AdminWriteResult>
}
