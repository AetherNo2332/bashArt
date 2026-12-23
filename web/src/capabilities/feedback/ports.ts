/**
 * feedback 能力包客户端端口（按能力轴拆分：用户轴 / 管理轴）。
 */

import type {
  CreateFeedbackRequest,
  FeedbackItem,
  FeedbackPage,
  ListAdminFeedbacksQuery,
  ListMyFeedbacksQuery,
  UpdateFeedbackRequest,
} from './contracts'

/** 用户反馈轴：提交新反馈与查询本人记录。 */
export interface FeedbackUserPort {
  /** `POST /feedbacks` */
  createFeedback(input: CreateFeedbackRequest, signal?: AbortSignal): Promise<FeedbackItem>
  /** `GET /feedbacks/mine` */
  listMyFeedbacks(query?: ListMyFeedbacksQuery, signal?: AbortSignal): Promise<FeedbackPage>
}

/** 管理面反馈轴：列表、详情、CAS 更新、归档与删除。 */
export interface FeedbackAdminPort {
  /** `GET /admin/feedbacks` */
  listAdminFeedbacks(query?: ListAdminFeedbacksQuery, signal?: AbortSignal): Promise<FeedbackPage>
  /** `GET /admin/feedbacks/{id}` */
  getFeedback(feedbackId: string, signal?: AbortSignal): Promise<FeedbackItem>
  /** `PATCH /admin/feedbacks/{id}`（携带 `expected_revision` CAS 校验） */
  updateFeedback(
    feedbackId: string,
    input: UpdateFeedbackRequest,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<FeedbackItem>
  /** `POST /admin/feedbacks/{id}/archive`（携带 `expected_revision` CAS 校验） */
  archiveFeedback(
    feedbackId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<FeedbackItem>
  /** `DELETE /admin/feedbacks/{id}` */
  deleteFeedback(feedbackId: string, signal?: AbortSignal): Promise<void>
}
