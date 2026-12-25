/**
 * 轴：登录审计台账。
 *
 * 归属：audit 能力包台账（登录 / 登出 / 注册 / OAuth 事件）。用户反馈已归 `feedback` 轴
 * （反馈是另一条能力包合同，不在这份治理台账里）。
 *
 * 归属判定：登录台账是「谁做了什么」的只读事实；与调用日志（analytics 轴）不是同一份台账。
 *
 * 可用性表达：读轴未接通时是空页回退；失败直接抛错。
 *
 * 失败语义：失败抛错，不返回 null。
 */

import type {
  AdminListPage,
  AdminLoginLogQuery,
  AdminRow,
} from '../types'

/** 登录审计轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AuditPorts {
  listLoginLogs(query?: AdminLoginLogQuery): Promise<AdminListPage<AdminRow>>
}
