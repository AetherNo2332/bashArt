/**
 * feedback 能力包客户端端口（管理员处置轴）。
 *
 * 一条能力轴一个接口：管理端分页读取、单行处置与硬删除同属「管理员处置」这条轴，
 * 共用同一份失败分类（非管理员 403 / 未知筛选 400 / 库不可用 503）。
 * 用户侧提交与「我的反馈」轴当前没有前端消费方，本包不声明空端口。
 */

import type {
  AdminFeedbackPageQuery,
  FeedbackDTO,
  FeedbackPageDTO,
  HandleFeedbackInput,
  SubmitFeedbackInput,
} from './contracts'

/** 管理员处置轴：真实 HTTP 适配在 `adapter.ts`，实现由 app 装配层注入。 */
export interface FeedbackAdminPort {
  /** 分页读取全部反馈；status / kind / keyword 空串即不过滤，未知取值由后端 400。 */
  pageFeedbacks(query: AdminFeedbackPageQuery, signal?: AbortSignal): Promise<FeedbackPageDTO>
  /** 处置单行（改状态 + 内部备注 + 可见回复），返回更新后的整行；失败抛分类化 `FeedbackError`。 */
  handleFeedback(id: string, input: HandleFeedbackInput, signal?: AbortSignal): Promise<FeedbackDTO>
  /** 硬删除单行（终态之后的显式删除，不可归档）；成功返回 204，失败抛分类化 `FeedbackError`。 */
  deleteFeedback(id: string, signal?: AbortSignal): Promise<void>
}

/** 用户侧提交 / 本人列表轴：真实 HTTP 适配在 `adapter.ts`，实现由 app 装配层注入。 */
export interface FeedbackUserPort {
  /** 提交一条反馈；返回提交后的整行；失败抛分类化 `FeedbackError`。 */
  submitFeedback(input: SubmitFeedbackInput, signal?: AbortSignal): Promise<FeedbackDTO>
  /** 分页读取本人反馈；失败抛分类化 `FeedbackError`。 */
  myFeedbacks(query: { page: number; page_size: number }, signal?: AbortSignal): Promise<FeedbackPageDTO>
}
