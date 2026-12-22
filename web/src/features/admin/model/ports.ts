import type {
  AdminUserAuditPageView,
  AdminUserCreditAccountView,
  AdminUserLedgerPageView,
  AdminUserTaskPageView,
  AdminBulkDisableResult,
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminListPage,
  AdminPromoterView,
  AffiliateSettingsView,
  AdminLoginLogQuery,
  AdminReference,
  AdminPaymentOrderQuery,
  AdminPaymentChannelCatalog,
  AdminPaymentChannelConfig,
  AdminPaymentChannelWrite,
  AdminPaymentOrderResult,
  AdminPaymentProbeResult,
  AdminPaymentProduct,
  AdminPaymentReconcileResult,
  AdminPaymentSettings,
  AdminPaymentSettingsWrite,
  AdminPaymentReconciliationItemQuery,
  AdminPaymentReconciliationQuery,
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
  AdminRow,
  AdminStorageGrantDraft,
  AdminStorageJobQuery,
  AdminStorageJobRow,
  AdminStorageOverviewView,
  AdminStorageProbe,
  AdminStorageResourceSort,
  AdminStorageResourceState,
  AdminStorageResourceStats,
  AdminUserDetailView,
  AdminUserDraft,
  AdminUserGroupDraft,
  AdminUserQuery,
  AdminUserUpdateDraft,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  AnalyticsOverview,
  AnnouncementWriteInput,
  BannerWriteInput,
  ChannelConfigImportResult,
ChannelModelWriteInput,
  ChannelWriteInput,
  BillingBulkResolveResult,
  BillingResolveDraft,
  LogicalModelDetailView,
  LogicalModelDraft,
  LogicalPriceSKUDraft,
  ProtocolListQuery,
  ProtocolMetadataDTO,
  LogicalRevisionDraft,
  LogicalRouteDraft,
  RedeemBatchCreateResult,
  RedeemBatchDraft,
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
 * 写操作分类结果：`ok=true` 携带存储后的 key 与存储层返回/回读的 revision；
 * 实体确有版本字段时为真实数字，动作型/无版本实体必须显式返回 `null`，不得伪造 0。
 * `ok=false` 携带机器可读 kind 与后端 message。不用 boolean / null 含糊表达失败。
 */
export type AdminWriteResult =
  | { ok: true; key: string; revision: number | null }
  | { ok: false; kind: string; message: string }

/**
 * 存储资源查询筛选（对齐 assets 管理面 `AdminResourceFilter` 的可表达字段）。
 * 空值不下发；`state` 与 `trashed` 同时给出且语义冲突时由后端返回 400。
 */
export interface AdminStorageResourceQuery {
  userId?: string
  keyword?: string
  kind?: string
  location?: string
  /** active / trashed / all；管理面缺省（不过滤）等价 all。 */
  state?: AdminStorageResourceState
  /** 回收站布尔过滤（与 state 二选一；面板用 state 表达）。 */
  trashed?: boolean
  sort?: AdminStorageResourceSort
  /** 项目 scope（wire `project_id`）。 */
  projectId?: string
  /** 画布 scope（wire `canvas_id`）。 */
  canvasId?: string
  /** 任意类型 scope；type 与 id 必须成对给出（wire `scope_type` + `scope_id`）。 */
  scopeType?: string
  scopeId?: string
  /** migration 00075 事实列过滤：供应商 / 桶 / 就绪状态；空值不下发。 */
  provider?: string
  bucket?: string
  /** `ready` / `uploading` / `blocked`；空值不下发。 */
  status?: string
  page?: number
  pageSize?: number
}

/** 批量删除仲裁摘要；`references` 为被引用资源的引用方明细（截断展示，`referenceTotal` 为全量）。 */
export interface AdminDeleteSummary {
  deleted: string[]
  failed: string[]
  referenced: string[]
  references: AdminReference[]
  referenceTotal: number
}

/** 上游模型候选行（admin 域纯类型，不含凭证）。 */
export interface UpstreamCandidateRow {
  modelKey: string
  displayName: string
  capability: string
  protocol: string
}

/** 上游连接 / 模型探测结果行。 */
export interface ProbeRow {
  ok: boolean
  detail: string
}

/** 管理面写动作结果（无 revision 的动作不携带存储键；失败给机器可读 kind 与 message）。 */
export type AdminActionResult = { ok: true } | { ok: false; kind: string; message: string }

export interface AdminPorts {
  // ── A 用户 / 权限 ────────────────────────────────────────────────────────
  listUsers(query?: AdminUserQuery): Promise<AdminListPage<AdminRow> | null>
  getUserDetail(userId: string): Promise<AdminUserDetailView | null>
  /** 单用户推广人投影；未接通 / 非推广人返回 null，不造本地假数字。 */
  getAdminPromoter(userId: string): Promise<AdminPromoterView | null>
  /** 返佣策略快照；推广人资格联动语义由此端口提供，未接通返回 null。 */
  getAffiliateSettings(): Promise<AffiliateSettingsView | null>
  createUser(req: AdminUserDraft): Promise<AdminActionResult>
  updateUser(userId: string, req: AdminUserUpdateDraft): Promise<AdminActionResult>
  disableUser(userId: string): Promise<AdminActionResult>
  bulkDisableUsers(userIds: string[]): Promise<AdminBulkDisableResult>
  listUserGroups(): Promise<AdminListPage<AdminRow> | null>
  /** 新建用户分组；分类化回执，不用 boolean/null 掩盖失败。 */
  createUserGroup(input: AdminUserGroupDraft): Promise<AdminActionResult>
  /** 按 id 编辑用户分组；`default` 分组受后端保护。 */
  updateUserGroup(id: string, input: AdminUserGroupDraft): Promise<AdminActionResult>
  /** 按 id 删除用户分组；`default` 分组受后端保护。 */
  deleteUserGroup(id: string): Promise<AdminActionResult>
  /** 读取分组当前显式渠道授权；读取失败 / 未接通返回 null（不当作空授权）。 */
  listUserGroupChannels(groupId: string): Promise<string[] | null>
  /** 以给定集合整体替换分组显式渠道授权；分类化回执。 */
  updateUserGroupChannels(groupId: string, channelIds: string[]): Promise<AdminActionResult>
  listLoginLogs(query?: AdminLoginLogQuery): Promise<AdminListPage<AdminRow> | null>
  listEmailLogs(): Promise<AdminListPage<AdminRow> | null>
  listFeedbacks(): Promise<AdminListPage<AdminRow> | null>

  // ── B 渠道 / 模型（B-03）────────────────────────────────────────────────
  listChannels(): Promise<AdminListPage<AdminRow> | null>
  listModels(): Promise<AdminListPage<AdminRow> | null>
  /**
   * 协议目录只读轴（`GET /admin/protocols`）：可按消费面 / 生成能力过滤。
   * 失败由装配层抛出分类化错误，调用方降级为空目录；不伪造协议行或能力声明。
   */
  listProtocols(query?: ProtocolListQuery): Promise<ProtocolMetadataDTO[]>
  /** 逻辑模型目录读轴（后台活跃模型投影）；未接通 / 失败返回 null，不造假数据。 */
  listLogicalModels(): Promise<AdminListPage<AdminRow> | null>
  // ── 逻辑模型目录写轴 / 详情读轴 ──────────────────────────────────────────
  /** 新建逻辑模型；草稿与能力包写 input 同形，异常自然抛出由 hook 落 failed。 */
  createLogicalModel(input: LogicalModelDraft): Promise<AdminWriteResult>
  /** 按 id 编辑逻辑模型（全列更新，草稿须带齐真实字段）。 */
  updateLogicalModel(id: string, input: LogicalModelDraft): Promise<AdminWriteResult>
  /** 归档逻辑模型（软删除）。 */
  archiveLogicalModel(id: string): Promise<AdminWriteResult>
  /** 发布一个不可变 revision（capability spec / default options JSON）。 */
  publishLogicalRevision(modelId: string, input: LogicalRevisionDraft): Promise<AdminWriteResult>
  /** 读取后台编辑详情；未接通 / 失败由 hook 落 unavailable，返回 null。 */
  getLogicalModelDetail(id: string): Promise<LogicalModelDetailView | null>
  /** 保存一条路由（id 缺省即新建）；供详情弹窗内部直接调用。 */
  saveLogicalRoute(input: LogicalRouteDraft): Promise<AdminWriteResult>
  /** 删除一条路由。 */
  deleteLogicalRoute(id: string): Promise<AdminWriteResult>
  /** 保存一条价格 SKU（id 缺省即新建）。 */
  saveLogicalPriceSKU(input: LogicalPriceSKUDraft): Promise<AdminWriteResult>
  /** 删除一条价格 SKU。 */
  deleteLogicalPriceSKU(id: string): Promise<AdminWriteResult>
  /** 渠道健康汇总（读时聚合、不轮询）；读取失败 / 未接通返回 null，不造假健康数据。 */
  listChannelHealth(): Promise<AdminChannelHealth[] | null>
  /** 逐模型健康度读轴（读时聚合，不轮询）；channelId 为空读全部渠道。失败 / 未接通返回 null。 */
  listChannelModelHealth(channelId?: string): Promise<AdminChannelModelHealth[] | null>
  /** 启停一个渠道模型。 */
  toggleChannelModel(id: string, enabled: boolean): Promise<AdminWriteResult>
  /** 按给定 id 顺序重排全部系统渠道。 */
  reorderChannels(ids: string[]): Promise<AdminWriteResult>
  /** 按给定 id 顺序重排某渠道的全部模型。 */
  reorderChannelModels(channelId: string, ids: string[]): Promise<AdminWriteResult>
  /** 拉取上游模型候选；未接通 / 失败返回 null。 */
  fetchUpstreamModels(channelId: string): Promise<UpstreamCandidateRow[] | null>
  /** 导入所选上游候选为渠道模型。 */
  importUpstreamModels(
    channelId: string,
    candidates: UpstreamCandidateRow[],
  ): Promise<AdminWriteResult>
  /** 探测一个渠道模型的上游连通性；未接通返回 null，探测失败保留原因。 */
  probeChannelModel(id: string): Promise<ProbeRow | null>
  /** 创建一个系统渠道；回执 revision 来自服务端返回实体。 */
  createChannel(input: ChannelWriteInput): Promise<AdminWriteResult>
  /** 更新一个系统渠道；密钥留空保留旧凭证。 */
  updateChannel(id: string, input: ChannelWriteInput): Promise<AdminWriteResult>
  /** 删除一个系统渠道；无实体版本，回执 revision 为 null。 */
  deleteChannel(id: string): Promise<AdminWriteResult>
  /** 创建或 upsert 一个渠道模型；回执 revision 来自服务端返回实体。 */
  createChannelModel(input: ChannelModelWriteInput): Promise<AdminWriteResult>
  /** 更新一个渠道模型。 */
  updateChannelModel(id: string, input: ChannelModelWriteInput): Promise<AdminWriteResult>
  /** 删除一个渠道模型；无实体版本，回执 revision 为 null。 */
  deleteChannelModel(id: string): Promise<AdminWriteResult>
  /** 导出系统渠道配置为凭证无关的 JSON Blob；失败返回 null（不伪造文件）。 */
  exportChannelsConfig(): Promise<Blob | null>
  /** 导入渠道配置文件（File）；逐渠道成败如实返回，分类化失败不吞。 */
  importChannelsConfig(file: File): Promise<ChannelConfigImportResult>

  // ── C 支付 / 额度 ───────────────────────────────────────────────────────
  /** 支付订单列表；query 按后端真实筛选项（含 page / pageSize）透传，空值不下发。 */
  listPayments(query?: AdminPaymentOrderQuery): Promise<AdminListPage<AdminRow> | null>
  listCreditOperations(): Promise<AdminListPage<AdminRow> | null>
  listRedemptionCodes(): Promise<AdminListPage<AdminRow> | null>
/** 推广佣金列表（capabilities/affiliate 后台佣金读轴）。 */
  listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null>
  /** payment 对账批次列表（capabilities/payment 管理员读轴；query 真实透传筛选与分页）。 */
  listPaymentReconciliations(
    query?: AdminPaymentReconciliationQuery,
  ): Promise<AdminListPage<AdminRow> | null>
  /** payment 对账明细列表（按批次 runId；query 透传 result / page / pageSize）。 */
  listPaymentReconciliationItems(
    runId: string,
    query?: AdminPaymentReconciliationItemQuery,
  ): Promise<AdminListPage<AdminRow> | null>
  /** billing 单批次兑换码列表（按批次 id；capabilities/billing 管理员读轴）。 */
  listRedeemCodes(batchId: string): Promise<AdminListPage<AdminRow> | null>
  /** billing 账单订单列表（capabilities/billing 管理员读轴）。 */
  listBillingOrders(): Promise<AdminListPage<AdminRow> | null>
  /**
   * 导出指定业务日（`YYYY-MM-DD`）的 payment 对账 CSV。
   * 成功返回真实 CSV Blob（无 Blob 即失败）；分类化失败以 `AdminFailure` 形状抛出
   * （含 forbidden / 校验 / 网络 / unavailable），由 UI 捕获并展示真实分类原因，
   * 不吞成 null、不伪造下载文件。
   */
  exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob>
  /** 导出订单 CSV；失败抛分类化 `AdminFailure`，不返回 null、不伪造文件。 */
  exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob>
  /** 导出对账批次 CSV；失败抛分类化 `AdminFailure`，不返回 null、不伪造文件。 */
  exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob>
  /** 导出指定批次对账明细 CSV（runId 必填）；失败抛分类化 `AdminFailure`，不伪造文件。 */
  exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob>
  /** 手动执行某业务日对账（真实 admin 写操作）；成功返回后端 ReconcileReport 投影。 */
  runPaymentReconciliation(
    day: string,
    signal?: AbortSignal,
  ): Promise<AdminPaymentReconcileResult>
  /** 向支付渠道查询一笔订单的当前状态（可能按凭据补记入账），返回真实订单或分类失败。 */
  queryPaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminPaymentOrderResult>
  /** 关闭一笔未支付订单（后端先查渠道再决定入账 / 关单），返回真实订单或分类失败。 */
  closePaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminPaymentOrderResult>

  // ── C 支付渠道配置管理面（P1a）───────────────────────────────────────────
  /** manifest 派生的渠道目录（字段声明 / 支付方式 / 能力均取自这里，不手写镜像）。 */
  listPaymentChannelCatalog(): Promise<AdminPaymentChannelCatalog[] | null>
  /** 已持久化的渠道脱敏配置列表。 */
  listPaymentChannelConfigs(): Promise<AdminPaymentChannelConfig[] | null>
  /** 单渠道脱敏配置（供配置抽屉按最新基线预填）。 */
  getPaymentChannelConfig(channelId: string): Promise<AdminPaymentChannelConfig | null>
  /** 保存一个新配置版本；revision 取后端 version，失败保留分类原因。 */
  savePaymentChannelConfig(
    channelId: string,
    write: AdminPaymentChannelWrite,
  ): Promise<AdminWriteResult>
  /** 启停渠道；revision 取后端 version。 */
  enablePaymentChannel(channelId: string, enabled: boolean): Promise<AdminWriteResult>
  /** 渠道连通性探测；未接通 / 失败返回 null，不造假成功。 */
  probePaymentChannel(channelId: string): Promise<AdminPaymentProbeResult | null>
  /** 单币种 / 汇率设置读轴。 */
  getPaymentSettings(): Promise<AdminPaymentSettings | null>
  /** 更新单币种 / 汇率设置。 */
  updatePaymentSettings(write: AdminPaymentSettingsWrite): Promise<AdminWriteResult>
  /**
   * 商品写轴（后端无 GET /products，列表读轴保持未接通返回 null，不造假目录）；
   * 新建 / 更新返回后端真实 Product 投影，启停同理。
   */
  listPaymentProducts(): Promise<AdminListPage<AdminRow> | null>
  createPaymentProduct(product: AdminPaymentProduct): Promise<AdminWriteResult>
  updatePaymentProduct(id: string, product: AdminPaymentProduct): Promise<AdminWriteResult>
  activatePaymentProduct(id: string, active: boolean): Promise<AdminWriteResult>
  /** 禁用兑换码批次（含其未兑换码；能力包写轴，分类化回执归一为 AdminWriteResult）。 */
  disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult>
  /** 禁用单条兑换码（能力包写轴，分类化回执归一为 AdminWriteResult）。 */
  disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult>
  /** 新建兑换码批次；成功回执携带一次性明文码清单（关闭后不可回显）。 */
  createRedeemBatch(draft: RedeemBatchDraft): Promise<RedeemBatchCreateResult>
  /** 单订单核对（settle 声明金额 / refund 整单剩余预授权）。 */
  resolveBillingOrder(draft: BillingResolveDraft): Promise<AdminWriteResult>
  /** 批量核对：逐条成败结果与分类计数如实返回。 */
  resolveBillingOrdersBatch(items: BillingResolveDraft[]): Promise<BillingBulkResolveResult>
  /** 按用户手工调额（赠送 / 扣减；memo 备注）。 */
  grantCredits(userId: string, amountMicrocredits: number, memo?: string): Promise<AdminWriteResult>
  getUserCreditAccounts(userIds: string[]): Promise<AdminUserCreditAccountView[]>
  getUserLedger(userId: string, query?: { entryType?: string; page?: number; pageSize?: number }): Promise<AdminUserLedgerPageView | null>
  getUserTasks(userId: string, query?: { status?: string; page?: number; pageSize?: number }): Promise<AdminUserTaskPageView | null>
  getUserAuditEvents(userId: string, query?: { page?: number; pageSize?: number }): Promise<AdminUserAuditPageView | null>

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
    expectedRevision?: number | Record<string, number>,
  ): Promise<AdminWriteResult>
  /** 读取后台 SMTP 配置（mail 能力包管理面轴）。 */
  getEmailConfig(): Promise<AdminRow | null>
  /** 保存后台 SMTP 配置；草稿中 password 留空表示保留已存凭证。 */
  saveEmailConfig(draft: AdminRow): Promise<AdminWriteResult>
  /** 向指定收件人发送一封测试邮件；经真实 transport 投递并记录日志。 */
  sendTestEmail(recipient: string, signal?: AbortSignal): Promise<AdminWriteResult>
  listStorageResources(query?: AdminStorageResourceQuery): Promise<AdminListPage<AdminRow> | null>
  deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary>
  /** 平台存储连接自检结论；后端故障由装配层归一为 null / 分类结果。 */
  testStorageConnection(): Promise<AdminStorageProbe | null>
  /** 读取平台存储 masked 配置；未接通 / 失败返回 null（不当作空配置）。 */
  getPlatformStorageConfig(): Promise<AdminPlatformStorageConfig | null>
  /**
   * CAS 保存平台存储配置；`expectedRevision` 为读到的乐观并发令牌。
   * 分类化回执：冲突 / 校验 / 不可用由 kind 与后端 message 表达，不伪造成功。
   */
  savePlatformStorageConfig(
    draft: AdminPlatformStorageDraft,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  /** 平台存储草稿自检；用草稿合并既有凭证跑一轮写 → 读回 → 删；失败返回 null。 */
  testPlatformStorageConfig(draft: AdminPlatformStorageDraft): Promise<AdminPlatformStorageProbe | null>
  /** 读取存储容量与分布统计；未接通返回 null。 */
  storageStats(): Promise<AdminStorageResourceStats | null>
  /** 跨用户读取一个资源原始字节，供后台预览 / 下载；未接通返回 null。 */
  readStorageResourceFile(id: string): Promise<Blob | null>
  /** 卸载 outbox 作业分页读轴；status 空串匹配全部，未接通 / 失败返回 null。 */
  listOffloadJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | null>
  /** 删除 outbox 作业分页读轴；status 空串匹配全部，未接通 / 失败返回 null。 */
  listDeletionJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | null>
  /** 按用户读取用量 / 有效额度 / 基础容量与账本；未接通或失败返回 null（不当作空账本）。 */
  getUserStorageOverview(userId: string): Promise<AdminStorageOverviewView | null>
  /** 向指定用户发放额度；分类化回执，不用 boolean/null 掩盖失败。 */
  issueUserStorageGrant(userId: string, draft: AdminStorageGrantDraft): Promise<AdminWriteResult>
  /** 撤销指定用户的一条额度；原因必填；分类化回执。 */
  revokeUserStorageGrant(userId: string, grantId: string, reason: string): Promise<AdminWriteResult>

  // ── G 公告 / 资源 / 记忆 ────────────────────────────────────────────────
  listAnnouncements(): Promise<AdminListPage<AdminRow> | null>
  listBannerAnnouncements(): Promise<AdminListPage<AdminRow> | null>
  /** 发布一条公告；返回分类化写结果，不用 boolean/null 掩盖失败。 */
  createAnnouncement(input: AnnouncementWriteInput): Promise<AdminWriteResult>
  /** 局部更新一条公告；expectedRevision 取行内 revision，冲突返回 conflict。 */
  updateAnnouncement(
    id: string,
    input: AnnouncementWriteInput,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  /** 关闭一条公告；必须携带行内 revision。 */
  closeAnnouncement(id: string, expectedRevision: number): Promise<AdminWriteResult>
  /** 新建一条常驻横幅。 */
  createBanner(input: BannerWriteInput): Promise<AdminWriteResult>
  /** 更新一条常驻横幅；expectedRevision 取行内 revision，冲突返回 conflict。 */
  updateBanner(
    id: string,
    input: BannerWriteInput,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  /** 删除一条常驻横幅。 */
  deleteBanner(id: string): Promise<AdminWriteResult>
  listAgentLessons(): Promise<AdminListPage<AdminRow> | null>

  // ── H 分析看板（B-06；明细恢复 B-04）─────────────────────────────────────
  getAnalyticsOverview(): Promise<AnalyticsOverview | null>
  listAnalyticsLogs(query: AnalyticsLogQuery): Promise<AdminListPage<AdminRow> | null>
  /** 调用日志详情（按 id 拉取单条脱敏记录）。 */
  getCallLogDetail(id: string): Promise<AdminRow | null>
  /** 调用日志聚合统计（总数 / 成功 / 失败 / 平均时延）。 */
  getCallLogStats(query: AnalyticsLogQuery): Promise<AnalyticsLogStats | null>
  /** 读取日志关联媒体字节；未接通 / 无媒体 / 分类化失败归一为 null，不造假文件。 */
  readCallLogMedia(id: string): Promise<Blob | null>
  /** 导出当前筛选的调用日志 CSV；未接通 / 分类化失败归一为 null，不造假文件。 */
  exportCallLogsCsv(query: AnalyticsLogQuery, signal?: AbortSignal): Promise<Blob | null>
}
