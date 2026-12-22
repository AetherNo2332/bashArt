/**
 * 轴：策略设置。
 *
 * 归属：policysettings 能力包（多键投影 + CAS 写）。
 *
 * 归属判定：策略键的读写与乐观并发令牌是同一条规则的一份所有者；不与其它域的策略快照重复声明。
 *
 * 可用性表达：读轴未接通返回 PolicySettingUnavailable（null），不当作「没有这条设置」。
 *
 * 失败语义：写轴 AdminWriteResult（冲突以 kind 表达）。
 */

import type {
  AdminRow,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 策略设置轴的「未接通」值：null（不是「没有这条设置」）。 */
export type PolicySettingUnavailable = null

/** 策略设置轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface PolicySettingPorts {
  getPolicySetting(scope: string): Promise<AdminRow | PolicySettingUnavailable>
  savePolicySetting(scope: string, draft: AdminRow, expectedRevision?: number | Record<string, number>): Promise<AdminWriteResult>
}
