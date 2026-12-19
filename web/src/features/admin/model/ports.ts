import type {
  AdminListPage,
  AdminRow,
  AnalyticsLogQuery,
  AnalyticsOverview,
} from './types'

/**
 * admin 域端口（纯类型声明）。IO 一律经此注入，业务组件不直接访问 services / 持久化。
 *
 * 后端合同未对齐的能力，端口返回 null / 空页；页面据此渲染外壳、表单骨架与空态，
 * 不造本地假成功提交链路。真实 wire 适配由 app 装配层注入实现了 `AdminPorts` 的适配器。
 *
 * 能力轴分组对齐侦察报告 §6：
 *  A identity/audit/billing；B provider/logicalmodel（B-03）；C billing/policysettings；
 *  D skills/tools（B-05/B-06）；E ecommerce module（B-06）；
 *  F policysettings/assets，其余 B-06；G assets/audit，其余 B-06；H 聚合看板（B-06，明细恢复 B-04）。
 */
/**
 * 写操作分类结果：`ok=true` 携带存储后的 key 与新 revision；`ok=false` 携带机器可读
 * kind 与后端 message。不用 boolean / null 含糊表达失败。
 */
export type AdminWriteResult =
  | { ok: true; key: string; revision: number }
  | { ok: false; kind: string; message: string }

/** 存储资源查询筛选（对齐 assets 管理面端口）。 */
export interface AdminStorageResourceQuery {
  userId?: string
  keyword?: string
  kind?: string
  location?: string
  page?: number
  pageSize?: number
}

/** 批量删除仲裁摘要。 */
export interface AdminDeleteSummary {
  deleted: string[]
  failed: string[]
  referenced: string[]
}

export interface AdminPorts {
  // ── A 用户 / 权限 ────────────────────────────────────────────────────────
  listUsers(): Promise<AdminListPage<AdminRow> | null>
  listUserGroups(): Promise<AdminListPage<AdminRow> | null>
  listLoginLogs(): Promise<AdminListPage<AdminRow> | null>
  listEmailLogs(): Promise<AdminListPage<AdminRow> | null>
  listFeedbacks(): Promise<AdminListPage<AdminRow> | null>

  // ── B 渠道 / 模型（B-03）────────────────────────────────────────────────
  listChannels(): Promise<AdminListPage<AdminRow> | null>
  listModels(): Promise<AdminListPage<AdminRow> | null>

  // ── C 支付 / 额度 ───────────────────────────────────────────────────────
  listPayments(): Promise<AdminListPage<AdminRow> | null>
  listCreditOperations(): Promise<AdminListPage<AdminRow> | null>
  listRedemptionCodes(): Promise<AdminListPage<AdminRow> | null>
/** 推广佣金列表（capabilities/affiliate 后台佣金读轴）。 */
  listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null>
  /** payment 对账批次列表（capabilities/payment 管理员读轴）。 */
  listPaymentReconciliations(): Promise<AdminListPage<AdminRow> | null>
  /** payment 对账明细列表（按批次 runId；capabilities/payment 管理员读轴）。 */
  listPaymentReconciliationItems(runId: string): Promise<AdminListPage<AdminRow> | null>
  /** billing 单批次兑换码列表（按批次 id；capabilities/billing 管理员读轴）。 */
  listRedeemCodes(batchId: string): Promise<AdminListPage<AdminRow> | null>
  /** billing 账单订单列表（capabilities/billing 管理员读轴）。 */
  listBillingOrders(): Promise<AdminListPage<AdminRow> | null>
  /**
   * 导出指定业务日（`YYYY-MM-DD`）的 payment 对账 CSV。未接通 / 分类化失败时
   * 返回 null（不伪造成功回执）；能力包端口失败抛分类错误，由装配层归一为 null。
   */
  exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob | null>
  /** 导出订单 CSV（复用当前读筛选；未接通 / 失败返回 null，不伪造文件）。 */
  exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob | null>
  /** 导出对账批次 CSV（复用当前读筛选；未接通 / 失败返回 null，不伪造文件）。 */
  exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob | null>
  /** 导出指定批次对账明细 CSV（runId 必填；未接通 / 失败返回 null，不伪造文件）。 */
  exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob | null>
  /** 禁用兑换码批次（含其未兑换码；能力包写轴，分类化回执归一为 AdminWriteResult）。 */
  disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult>
  /** 禁用单条兑换码（能力包写轴，分类化回执归一为 AdminWriteResult）。 */
  disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult>

  // ── D 技能 / 扩展（B-05/B-06）───────────────────────────────────────────
  listPlugins(): Promise<AdminListPage<AdminRow> | null>
  listWorkbenchTools(): Promise<AdminListPage<AdminRow> | null>
  listPoseLibrary(): Promise<AdminListPage<AdminRow> | null>
  listSkills(): Promise<AdminListPage<AdminRow> | null>
  listSkillCategories(): Promise<AdminListPage<AdminRow> | null>
  listPromptTemplates(): Promise<AdminListPage<AdminRow> | null>

  // ── E 电商配置（B-06）───────────────────────────────────────────────────
  getEcommerceAgentConfig(): Promise<AdminRow | null>
  listEcommerceKnowledge(): Promise<AdminListPage<AdminRow> | null>
  listEcommerceSkills(): Promise<AdminListPage<AdminRow> | null>
  listEcommerceCategories(): Promise<AdminListPage<AdminRow> | null>

  // ── F 系统设置 ──────────────────────────────────────────────────────────
  getPolicySetting(scope: string): Promise<AdminRow | null>
  savePolicySetting(
    scope: string,
    draft: AdminRow,
    expectedRevision?: number,
  ): Promise<AdminWriteResult>
  listStorageResources(query?: AdminStorageResourceQuery): Promise<AdminListPage<AdminRow> | null>
  deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary>

  // ── G 公告 / 资源 / 记忆 ────────────────────────────────────────────────
  listAnnouncements(): Promise<AdminListPage<AdminRow> | null>
  listBannerAnnouncements(): Promise<AdminListPage<AdminRow> | null>
  listAgentLessons(): Promise<AdminListPage<AdminRow> | null>

  // ── H 分析看板（B-06；明细恢复 B-04）─────────────────────────────────────
  getAnalyticsOverview(): Promise<AnalyticsOverview | null>
  listAnalyticsLogs(query: AnalyticsLogQuery): Promise<AdminListPage<AdminRow> | null>
}
