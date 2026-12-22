/**
 * 轴：用户维度明细读。
 *
 * 归属：billing 账本 / task 任务 / audit 审计三处能力包的管理端读投影。
 *
 * 归属判定：这四个读轴是「单个用户在其它能力域里的事实投影」，各自归对应能力包所有，只组合给用户详情抽屉消费；本轴不拥有任何写规则，故与用户账户轴分开。
 *
 * 可用性表达：账本 / 任务 / 审计读轴未接通或失败返回 UserInspectionUnavailable（null），不返回空分页冒充事实；余额批量读轴没有「实体缺失」语义，未接通返回空集合。
 *
 * 失败语义：三个分页读轴 null = 不可用；余额读轴返回真实账户集合。
 */

import type {
  AdminUserAuditPageView,
  AdminUserCreditAccountView,
  AdminUserLedgerPageView,
  AdminUserTaskPageView,
} from '../types'

/** 用户维度明细读轴的「未接通 / 读取失败」值：null（不当作空账本）。 */
export type UserInspectionUnavailable = null

/** 用户维度明细读轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface UserInspectionPorts {
  getUserCreditAccounts(userIds: string[]): Promise<AdminUserCreditAccountView[]>
  getUserLedger(userId: string, query?: { entryType?: string; page?: number; pageSize?: number }): Promise<AdminUserLedgerPageView | UserInspectionUnavailable>
  getUserTasks(userId: string, query?: { status?: string; page?: number; pageSize?: number }): Promise<AdminUserTaskPageView | UserInspectionUnavailable>
  getUserAuditEvents(userId: string, query?: { page?: number; pageSize?: number }): Promise<AdminUserAuditPageView | UserInspectionUnavailable>
}
