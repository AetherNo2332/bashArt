/**
 * 轴：身份登录活跃指标（identity activity）。
 *
 * 归属：identity 能力包管理面只读聚合（DAU / WAU / MAU + 逐日趋势）。
 *
 * 归属判定：登录活跃口径由 identity 登录 / 会话事实唯一拥有；调用台账的独立用户数属于
 * channeladmin 分析轴，与本轴分开，不互相替代。
 *
 * 可用性表达：读轴未接通或失败返回 IdentityActivityUnavailable（null），不渲染假 0 或假趋势。
 *
 * 失败语义：只读聚合，无写轴；失败归一 null，不上抛半成品。
 */

import type { AdminActivityMetrics } from '../types'

/** 活跃指标轴的「未接通 / 读取失败」值：null（不造零值指标）。 */
export type IdentityActivityUnavailable = null

/** 身份登录活跃指标轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface IdentityActivityPorts {
  /** 读取概览登录活跃聚合；未接通 / 失败归一 null，不造假零值。 */
  getActivityMetrics(days?: number): Promise<AdminActivityMetrics | IdentityActivityUnavailable>
}
