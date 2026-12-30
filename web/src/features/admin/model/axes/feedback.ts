/**
 * 轴：用户反馈管理员处置。
 *
 * 归属：feedback 能力包（`GET /admin/feedback` 分页 + `PATCH /admin/feedback/{id}` 处置）。
 * 用户侧提交 / 「我的反馈」属于同一能力包的本人轴，当前没有前端消费方，不在本轴声明。
 *
 * 可用性表达：列表读轴未接通 / 失败返回 FeedbackUnavailable（null），不当作空收件箱。
 *
 * 失败语义：处置写轴返回 AdminFeedbackHandleResult（成功携带整行，失败保留分类化 kind / message）。
 */

import type {
  AdminFeedbackHandleDraft,
  AdminFeedbackHandleResult,
  AdminFeedbackPage,
  AdminFeedbackQuery,
} from '../types'

/** 列表读轴的「未接通 / 读取失败」值：null（不当作「没有反馈」）。 */
export type FeedbackUnavailable = null

/** 反馈处置轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface FeedbackAdminPorts {
  /** 分页读取全部反馈；status / kind / keyword 为 null 即不过滤。 */
  listFeedbacks(query: AdminFeedbackQuery): Promise<AdminFeedbackPage | FeedbackUnavailable>
  /** 处置单行（改状态 + 内部备注 + 可见回复）；成功后刷新该行。 */
  handleFeedback(id: string, draft: AdminFeedbackHandleDraft): Promise<AdminFeedbackHandleResult>
  /**
   * 硬删除单行（终态之后的显式删除，不可归档）；未接通时调用方按 unavailable 回执处理。
   * 可选接线：装配层未注入时面板不展示删除动作。
   */
  deleteFeedback?(id: string): Promise<AdminFeedbackHandleResult>
}
