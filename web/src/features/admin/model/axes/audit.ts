/**
 * 轴：登录审计与用户反馈。
 *
 * 归属：audit 能力包台账（登录 / 登出 / 注册 / OAuth 事件）；反馈读轴暂无能力包供给。
 *
 * 归属判定：登录台账与用户反馈是两条「谁做了什么 / 谁说了什么」的只读事实，不含写规则；与调用日志（analytics 轴）不是同一份台账。
 *
 * 可用性表达：两条读轴未接通时是空页回退；失败直接抛错。
 *
 * 失败语义：失败抛错，不返回 null。
 */

import type {
  AdminFeedbackItem,
  AdminFeedbackMutationResult,
  AdminFeedbackQuery,
  AdminFeedbackUpdateDraft,
  AdminListPage,
  AdminLoginLogQuery,
  AdminRow,
} from '../types'
import type { AdminActionResult } from './shared'

/** 登录审计与用户反馈轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AuditPorts {
  listLoginLogs(query?: AdminLoginLogQuery): Promise<AdminListPage<AdminRow>>
  listFeedbacks(query?: AdminFeedbackQuery): Promise<AdminListPage<AdminRow>>
  getFeedback(id: string): Promise<AdminFeedbackItem | null>
  updateFeedback(
    id: string,
    draft: AdminFeedbackUpdateDraft,
    expectedRevision: number,
  ): Promise<AdminFeedbackMutationResult>
  archiveFeedback(id: string, expectedRevision: number): Promise<AdminFeedbackMutationResult>
  deleteFeedback(id: string): Promise<AdminActionResult>
}
