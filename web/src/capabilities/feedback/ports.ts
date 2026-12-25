/**
 * feedback 能力包客户端端口（管理员处置轴）。
 *
 * 一条能力轴一个接口：管理端分页读取与单行处置同属「管理员处置」这条轴，
 * 共用同一份失败分类（非管理员 403 / 未知筛选 400 / 库不可用 503）。
 * 用户侧提交与「我的反馈」轴当前没有前端消费方，本包不声明空端口。
 */

import type {
  AdminFeedbackPageQuery,
  FeedbackDTO,
  FeedbackHandleInput,
  FeedbackPageDTO,
  MyFeedbackPageQuery,
  SubmitFeedbackInput,
} from './contracts'

/** 用户侧提交与「我的反馈」轴：真实 HTTP 适配在 `adapter.ts`。 */
export interface FeedbackUserPort {
  /** 分页读取当前登录用户本人的反馈列表（`GET /api/feedback`）。 */
  myFeedbacks(query?: MyFeedbackPageQuery, signal?: AbortSignal): Promise<FeedbackPageDTO>
  /** 提交一条反馈（`POST /api/feedback`），返回创建后的用户可见投影。 */
  submitFeedback(input: SubmitFeedbackInput, signal?: AbortSignal): Promise<FeedbackDTO>
}

/** 管理员处置轴：真实 HTTP 适配在 `adapter.ts`，实现由 app 装配层注入。 */
export interface FeedbackAdminPort {
  /** 分页读取全部反馈；status / kind 空串即不过滤，未知取值由后端 400。 */
  pageFeedbacks(query: AdminFeedbackPageQuery, signal?: AbortSignal): Promise<FeedbackPageDTO>
  /** 处置单行（改状态 + 写备注 / 答复），返回更新后的整行；失败抛分类化 `FeedbackError`。 */
  handleFeedback(id: string, input: FeedbackHandleInput, signal?: AbortSignal): Promise<FeedbackDTO>
  /** 硬删除单行（`DELETE /admin/feedback/{id}`，204）；失败抛分类化 `FeedbackError`。 */
  deleteFeedback(id: string, signal?: AbortSignal): Promise<void>
}
