/**
 * admin 域纯类型声明。不 import React / services / 兄弟层（G3）。
 *
 * 配置对象注册表是唯一声明真源：导航、路由解析、表单 / 列表渲染器都从这里派生，
 * 不在 UI 里另写一份 section → 文案 / 控件映射。
 */

import type {
  FeedbackDTO as AdminFeedbackRow,
  FeedbackPageDTO as AdminFeedbackPage,
} from '@/capabilities/feedback'
import type {
  BuildSummaryDTO as AdminBuildSummary,
  DatabaseStatsDTO as AdminDatabaseStats,
  PerformanceSnapshotDTO as AdminPerformanceSnapshot,
  ProcessRuntimeDTO as AdminProcessRuntime,
  ProcessSnapshotDTO as AdminProcessSnapshot,
  RedisStatsDTO as AdminRedisStats,
} from '@/capabilities/observability'
import type { GroupOverrideWire } from '@/capabilities/logicalmodel'
import type { PriceTierSelectorWire } from '@/capabilities/providercatalog'
import type { ResultKind } from './payment-enums'

export type { ResultKind } from './payment-enums'

/** 七个配置对象组（侦察报告 §1 分组 A–H，E 电商配置已退役）。 */
export type GroupId = 'A' | 'B' | 'C' | 'D' | 'F' | 'G' | 'H'

/** 配置对象页面形态：总览 / 日志 / 列表 / 表单 / 专用面板。 */
export type ConfigKind =
  | 'overview'
  | 'logs'
  | 'list'
  | 'form'
  | 'platform-storage'
  | 'storage-quota-policy'
  | 'task-policy'
  | 'identity-policy'
  | 'assets-policy'
  | 'model-defaults'
  | 'system-performance'
  | 'feedback-inbox'
  | 'response-interception'
  | 'provider-catalog'
  | 'affiliate-policy'

/** 表单字段控件种类。 */
export type FieldKind =
  | 'text'
  | 'password'
  | 'number'
  | 'switch'
  | 'select'
  | 'textarea'
  | 'json'

/**
 * 后端合同缺口标注（对齐 backlog B-03/B-04/B-05/B-06；capability = 现有能力包可接）。
 * 仅真实缺后端 / 断链的配置对象声明 gap；已接通项不声明，页面不再展示失真的占位提示。
 */
export type GapId = 'B-03' | 'B-04' | 'B-05' | 'B-06' | 'capability'

export interface FieldOption {
  value: string
  labelKey: string
}

/** 声明式提示链接：随字段说明渲染的站内跳转，不按字段名在 UI 里分派。 */
export interface ConfigHintLink {
  /** 站内路由路径（如 `/admin/skill-curation`）。 */
  to: string
  /** 链接文案 key（渲染期 t()）。 */
  labelKey: string
}

export interface ConfigField {
  key: string
  labelKey: string
  kind: FieldKind
  required?: boolean
  hintKey?: string
  /** 可选提示链接；由 ConfigForm 通用渲染，点击经注入的 onNavigate 跳转。 */
  hintLink?: ConfigHintLink
  /**
   * 数字字段允许留空：空值不报 invalid，保存时不下发该键，由后端在缺失 / 0 时
   * 回落内置默认。仅对后端文档可缺省的字段开启（如 `agent.policy` 的预算字段）。
   */
  allowEmpty?: boolean
  placeholderKey?: string
  min?: number
  max?: number
  options?: readonly FieldOption[]
  /**
   * 后端设置键（policysettings 写入 / 读取用）。缺省回退到 `key`；
   * 形如 `linuxdo_oauth.client_id` 的嵌套键由适配器拆进对应 JSON 对象。
   */
  policyKey?: string
}

export interface ConfigColumn {
  key: string
  labelKey: string
  /** 列值渲染描述符：'badge' 表示按状态徽章渲染。 */
  toneKey?: string
}

/** 列表筛选项控件种类（声明式渲染：config-list 据此选输入控件）。 */
export type ConfigFilterKind = 'text' | 'select'

/**
 * 列表筛选项声明：一条筛选 = 一条查询参数轴。
 * - `key` 是域内草稿键；透传到端口查询对象的参数名缺省回退 `key`，可由 `paramKey` 覆盖；
 * - 选项表（select）与字段声明同源，不另写第二份候选枚举；
 * - 筛选项只声明「筛什么 / 什么控件」，具体失败语义与空值不下发由适配层裁决。
 */
export interface ConfigFilter {
  key: string
  labelKey: string
  kind: ConfigFilterKind
  options?: readonly FieldOption[]
  /** 透传到端口查询对象的参数名；缺省回退 `key`。 */
  paramKey?: string
  /** 文本框占位文案 key（text 控件）。 */
  placeholderKey?: string
}

/**
 * 声明期动作意图：消费方按它查唯一策略表执行（不按 `key` 分发文案或控件）。
 * 联合类型随需扩展；未声明 intent 的存量动作在 UI 保持禁用。
 */
export type AdminActionIntent =
  | 'sendTestEmail'
  | 'toggleChannelModel'
  | 'probeChannelModel'
  | 'reorderChannelUp'
  | 'reorderChannelDown'
  | 'fetchUpstream'
  | 'importUpstream'
  | 'exportPaymentOrders'
  | 'exportPaymentRuns'
  | 'exportPaymentItems'
  | 'createAnnouncement'
  | 'editAnnouncement'
  | 'closeAnnouncement'
  | 'createBanner'
  | 'editBanner'
  | 'deleteBanner'
| 'deleteStorageResources'
  | 'createUserGroup'
  | 'editUserGroup'
  | 'deleteUserGroup'
  | 'createChannel'
  | 'editChannel'
  | 'deleteChannel'
  | 'createChannelModel'
  | 'editChannelModel'
  | 'deleteChannelModel'
  | 'createRedeemBatch'
  | 'disableRedemptionBatch'
  | 'disableRedemptionCode'
  | 'resolveBillingOrder'
  | 'resolveBillingOrdersBatch'
  | 'grantCredits'
  | 'runPaymentReconciliation'
  | 'queryPaymentOrder'
  | 'closePaymentOrder'
  | 'refundPaymentOrder'
  | 'exportChannelsConfig'
  | 'importChannelsConfig'
  | 'createLogicalModel'
  | 'editLogicalModel'
  | 'archiveLogicalModel'
  | 'editPaymentChannelConfig'
  | 'enablePaymentChannel'
  | 'probePaymentChannel'
  | 'refreshPaymentChannelCatalog'
  | 'createPaymentProduct'
  | 'updatePaymentProduct'
  | 'activatePaymentProduct'
  | 'updatePaymentSettings'

export interface ConfigAction {
  key: string
  labelKey: string
  variant?: 'default' | 'outline' | 'ghost' | 'subtle' | 'danger'
  /** 声明期即禁用（后端合同未到位的动作）。 */
  disabled?: boolean
  /** 动作意图：有值才允许绑定执行；缺省即不可执行的声明占位。 */
  intent?: AdminActionIntent
}

/** 行内动作声明（公告/横幅每行的编辑、关闭、删除）。 */
export interface ConfigRowAction {
  key: string
  labelKey: string
  intent: AdminActionIntent
  variant?: 'default' | 'outline' | 'ghost' | 'subtle' | 'danger'
  /** 行状态命中时隐藏该动作（如已关闭公告不再展示“关闭”）。 */
  hideWhenStatus?: string
  /** 允许状态白名单：声明后仅当行状态命中其中之一时展示该动作（可退款状态才展示“退款”）。 */
  showWhenStatus?: readonly string[]
}

/** 一个后台配置对象的声明（路由 / 组 / 文案 key / 字段 / 动作 / 缺口）。 */
export interface AdminConfig {
  id: string
  group: GroupId
  /** 路由模板，参数段以 `:param` 书写。 */
  route: string
  titleKey: string
  descriptionKey: string
  kind: ConfigKind
  /** 真实缺口标注；已接通配置对象不声明，PageFrame 不渲染缺口 Notice。 */
  gap?: GapId
  /** 缺口说明文案 key（渲染期 t()）；与 `gap` 成对声明。 */
  gapLabelKey?: string
  /** 端口方法名（对应 AdminPorts 上的一条能力轴）。 */
  port: string
  /** 声明的后端设置 key（policysettings 写入 / 读取用）；缺省回退到 `id`。 */
  policyKey?: string
  fields?: readonly ConfigField[]
  columns?: readonly ConfigColumn[]
  actions?: readonly ConfigAction[]
  /** 行内动作（按行触发）；与工具栏 `actions` 分开声明。 */
  rowActions?: readonly ConfigRowAction[]
  /** 声明式筛选项（config-list 据此渲染筛选条）；缺省即无筛选条。 */
  filters?: readonly ConfigFilter[]
  /** 默认每页条数；缺省 20。分页档位固定 20 / 50 / 100。 */
  defaultPageSize?: number
  /** 行次级抽屉（明细 / 单码列表）；缺省即纯列表。 */
  detail?: ConfigDetail
}

/** 行次级抽屉声明：主表一行打开抽屉，经 `port` 按 `rowIdKey` 拉取次级列表。 */
export interface ConfigDetail {
  /** 次级列表端口方法名（对应 AdminPorts 上一条读轴）。 */
  port: string
  /** 抽屉标题文案 key。 */
  titleKey: string
  /** 主表行上取次级列表入参的字段名（如批次 / 运行 id）。 */
  rowIdKey: string
  columns: readonly ConfigColumn[]
}

/** 列表行的宽松值类型：真实 wire 适配后再收窄为具名 DTO。内部映射（如每键 revision 基线）以嵌套对象存放，不进表单草稿字段。 */
export type AdminRowValue = string | number | boolean | null | Record<string, unknown> | AdminRowValue[]
export type AdminRow = Record<string, AdminRowValue>

export interface AdminListPage<T> {
  rows: T[]
  total: number
  page: number
  pageSize?: number
  /** 能力包回传的统计快照（如邮件日志 last_24h）；键名由能力包合同定义。 */
  stats?: Record<string, number>
}

/** 平台存储连接自检结论（经装配层从资产能力包 DTO 归一为域形状）。 */
export interface AdminStorageProbe {
  ok: boolean
  message: string
  testedAt: string
  digest: string
  bytes: number
}

/**
 * 平台存储配置提交草稿（admin 域 camelCase；适配器翻译成 wire snake_case）。
 * 凭证留空表示保留既有密封凭证；非空明文由后端 codec 密封后落库。
 */
export interface AdminPlatformStorageDraft {
  driver: string
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  cdnAuthMode: string
  requireCDN: boolean
  allowPrivateProxy: boolean
  pathStyle: boolean
  s3Preset: string
  accessKeyID: string
  accessKeySecret: string
  sessionToken: string
}

/** 平台存储 masked 配置投影（管理面读轴；不回显 secret，只表达是否已配置）。 */
export interface AdminPlatformStorageConfig {
  driver: string
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  cdnAuthMode: string
  requireCDN: boolean
  allowPrivateProxy: boolean
  pathStyle: boolean
  s3Preset: string
  hasAccessKeySecret: boolean
  hasSessionToken: boolean
  testedDigest: string
  testedAt: string
  revision: number
  updatedBy: string
  updatedAt: string
}

/** 平台存储自检结论（域投影；reason 为后端稳定判定 token）。 */
export interface AdminPlatformStorageProbe {
  ok: boolean
  reason: string
  message: string
  digest: string
  bytes: number
  testedAt: string
}

/** 一条按 kind / location 聚合的资源统计。 */
export interface AdminResourceStat {
  key: string
  resources: number
  storedBytes: number
}

/** 被引用资源的引用方明细（取不到的字段留空，不编造）。 */
export interface AdminReference {
  resourceId: string
  kind: string
  id: string
  title: string
}

/** 渠道健康汇总条目里的一条近期失败（脱敏后的调用日志摘要）。 */
export interface AdminChannelRecentFailure {
  modelKey: string
  failureCode: string
  summary: string
  createdAt: string
}

/**
 * 渠道健康汇总（`GET /admin/channel-health` 的域投影）。
 * 后端按已存调用日志读时聚合，前端只在进入渠道页时读一次，不做轮询。
 * `lastFailureAt` 为空串表示尚无失败记录（后端零值时间不直接展示）。
 */
export interface AdminChannelHealth {
  channelId: string
  channelName: string
  enabled: boolean
  calls24h: number
  success24h: number
  failure24h: number
  calls7d: number
  success7d: number
  failure7d: number
  lastFailureAt: string
  recentFailures: AdminChannelRecentFailure[]
}

/**
 * 逐模型健康度快照（`GET /admin/channel-models/health` 的域投影）。
 * 后端按已存调用日志读时聚合，前端只在进入渠道模型页时读一次，不做轮询。
 * `successRate24h` / `successRate7d` 为 null 表示窗口内无请求；可选字符串归一为空串。
 */
export interface AdminChannelModelHealth {
  channelId: string
  channelName: string
  modelKey: string
  requests24h: number
  succeeded24h: number
  failed24h: number
  successRate24h: number | null
  requests7d: number
  succeeded7d: number
  failed7d: number
  successRate7d: number | null
  p95LatencyMs24h: number
  recentResults: boolean[]
  lastErrorCode: string
  lastFailedAt: string
  lastCalledAt: string
}

/** 资源列表状态筛选（对齐 assets `AdminResourceFilter.state`；`all` 等价不过滤状态）。 */
export type AdminStorageResourceState = 'active' | 'trashed' | 'all'

/** 资源列表排序白名单（对齐 assets `ASSETS_RESOURCE_SORTS`）。 */
export type AdminStorageResourceSort =
  | 'created_at_desc'
  | 'created_at_asc'
  | 'stored_bytes_desc'
  | 'stored_bytes_asc'

/** 卸载 / 删除 outbox 摘要（对齐后端 `OffloadSummary` / `DeletionSummary`）。 */
export interface AdminOutboxSummary {
  pending: number
  failed: number
  pendingBytes: number
  oldestPending: string
  lastErrorCode: string
}

/** 存储容量与分布统计（后台资源面板头部指标）。 */
export interface AdminStorageResourceStats {
  totalResources: number
  totalStoredBytes: number
  byKind: AdminResourceStat[]
  byLocation: AdminResourceStat[]
  /** 按位置推导的供应商口径（local / remote）。 */
  byProvider: AdminResourceStat[]
  readyResources: number
  uploadingResources: number
  blockedResources: number
  offload: AdminOutboxSummary
  deletion: AdminOutboxSummary
  pendingOffload: number
  failedDeletion: number
  /** ready 状态头计数（与 readyResources 同口径）。 */
  readyCount: number
  /** 资源声明字节（size_bytes，未知 0 退化为持久化字节）。 */
  logicalBytes: number
  /** 实际占用后端存储的持久化字节。 */
  physicalBytes: number
  /** 物理字节按记录位置拆分：本地 / 远端。 */
  localBytes: number
  remoteBytes: number
}

/** 卸载 / 删除 outbox 作业行（admin 域投影；时间 RFC3339，空串表示无记录）。 */
export interface AdminStorageJobRow {
  id: string
  resourceId: string
  userId: string
  /** 卸载作业的本地路径 / 删除作业的对象键，按来源不同。 */
  location: string
  size: number
  status: string
  attempts: number
  nextAttemptAt: string
  lastError: string
  createdAt: string
  updatedAt: string
}

/** outbox 作业列表查询（status 空串匹配全部）。 */
export interface AdminStorageJobQuery {
  status?: string
  page?: number
  pageSize?: number
}

/**
 * 额度账本行状态（域派生；后端行不直接给状态枚举）。
 * - `active`：未撤销、未过期、已生效；
 * - `expired`：已过有效期且未撤销；
 * - `revoked`：已被管理员撤销；
 * - `pending`：生效时间尚在未来。
 */
export type AdminStorageGrantStatus = 'active' | 'expired' | 'revoked' | 'pending'

/** 一条额度账本行（admin 域投影；时间为 RFC3339，空串表示未设置）。 */
export interface AdminStorageGrantRow {
  id: string
  userId: string
  source: string
  productName: string
  bytes: number
  durationDays: number
  startsAt: string
  expiresAt: string
  revokedAt: string
  revokedBy: string
  revokeReason: string
  referenceKey: string
  note: string
  createdBy: string
  createdAt: string
  status: AdminStorageGrantStatus
}

/** 单用户存储用量概览（后台面板头部指标 + 账本列表）。 */
export interface AdminStorageOverviewView {
  userId: string
  usedBytes: number
  reservedBytes: number
  effectiveBytes: number
  baseBytes: number
  grants: AdminStorageGrantRow[]
  /** 配额超额 / 宽限过期 / 只读（后端读路径派生，前端不重算；缺省按未超额）。 */
  overLimit?: boolean
  overLimitSince?: string
  graceExpired?: boolean
  readOnly?: boolean
  purchasedBytes?: number
  nextExpiresAt?: string
}

/** 发放额度草稿（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface AdminStorageGrantDraft {
  /** 字节数，必须 > 0。 */
  bytes: number
  /** 有效期天数 0..3650；0 表示永久。 */
  durationDays: number
  note: string
  /** 可选幂等键；留空不下发。 */
  referenceKey?: string
}

/** 运行总览 KPI 汇总（域投影；`successRate` 0..1，无请求时为 null）。 */
export interface AnalyticsKpi {
  total: number
  succeeded: number
  failed: number
  successRate: number | null
  avgLatencyMs: number
  p95LatencyMs: number
  uniqueUsers: number
}

/** 运行总览按日趋势点。 */
export interface AnalyticsTrendPoint {
  day: string
  requests: number
  succeeded: number
  failed: number
  successRate: number | null
  avgLatencyMs: number
}

/** 运行总览按模型聚合统计行。 */
export interface AnalyticsModelStat {
  model: string
  capability: string
  requests: number
  succeeded: number
  failed: number
  successRate: number | null
  uniqueUsers: number
  avgLatencyMs: number
  /** 后端已发；adapter 已投影，缺省时展示 / 导出为空。 */
  p50LatencyMs?: number
  /** 后端已发；adapter 已投影，缺省时展示 / 导出为空。 */
  p95LatencyMs?: number
}

/** 运行总览按用户聚合统计行。 */
export interface AnalyticsUserStat {
  userId: string
  requests: number
  succeeded: number
  failed: number
  successRate: number | null
  lastSeenAt: string
  /** 后端已发；adapter 已投影，缺省为空。 */
  topModels?: string[]
  /** 后端已发；adapter 已投影，缺省为空。 */
  userDisplayName?: string
}

/** 运行总览失败归因聚合行。 */
export interface AnalyticsFailureStat {
  model: string
  capability: string
  errorSummary: string
  count: number
  lastSeenAt: string
  /** 后端已发；adapter 已投影，缺省为空。 */
  errorType?: string
}

/** 运行总览分析看板（域投影；空集合为 `[]`，models/users/failures 后端截断 ≤50）。 */
export interface AnalyticsOverview {
  from: string
  to: string
  kpi: AnalyticsKpi
  trend: AnalyticsTrendPoint[]
  models: AnalyticsModelStat[]
  users: AnalyticsUserStat[]
  failures: AnalyticsFailureStat[]
}

/**
 * 调用日志筛选（对齐后端 `readCallLogFilter` 的 query 参数）。
 * `null` 表示未设置该筛选项；装配层映射时省略不下发。
 */
export interface AnalyticsLogQuery {
  page: number
  pageSize?: number
  status: string | null
  model: string | null
  user: string | null
  channel: string | null
  capability: string | null
  keyword?: string | null
  /** 起始时间（含），RFC3339；空 / null 不下发。 */
  from?: string | null
  /** 结束时间（含），RFC3339；空 / null 不下发。 */
  to?: string | null
  /** operation 精确过滤；null / 空串不下发。 */
  operation?: string | null
}

/** 调用日志聚合统计（后端 `CallLogStats` 的域投影）。 */
export interface AnalyticsLogStats {
  total: number
  succeeded: number
  failed: number
  avgLatencyMs: number
}

/** 媒体恢复决策词表（对齐后端 task 归属的闭集）。 */
export type CallLogRecoveryDecision = 'restore_charge' | 'waive'

/** 单条 / 批量媒体恢复草稿；幂等键可省略。 */
export interface CallLogRecoveryDraft {
  logId: string
  decision: CallLogRecoveryDecision
  amountMicrocredits: number
  reason: string
  idempotencyKey?: string
}

/** URL 转存恢复草稿；上游请求 ID / 幂等键可省略。 */
export interface CallLogUrlRecoveryDraft {
  logId: string
  /** 待转存的上游媒体 URL（仅 http/https，host 非空）。 */
  url: string
  providerRequestId?: string
  decision: CallLogRecoveryDecision
  amountMicrocredits: number
  reason: string
  idempotencyKey?: string
}

/** 逐条恢复回执；`error` 为后端稳定错误码，成功时缺省。 */
export interface CallLogRecoveryReceipt {
  logId: string
  taskId?: string
  orderId?: string
  status: string
  replayed: boolean
  error?: string
}

/** 批量恢复部分成功回执；逐条成败如实展示。 */
export interface CallLogRecoveryBatchResult {
  items: CallLogRecoveryReceipt[]
}

/** query-task 命中的关联媒体资源标识（域投影；只读）。 */
export interface CallLogUpstreamTaskResource {
  id: string
  kind: string
  role: string
  name: string
}

/** 上游任务查询结果快照（query-task 链路未接通时不伪造状态）。 */
export interface CallLogUpstreamTask {
  taskId?: string
  orderId?: string
  providerRequestId?: string
  status?: string
  providerStatus?: string
  recovered: boolean
  replayed?: boolean
  resource?: CallLogUpstreamTaskResource
}

/** 单条上游任务查询失败原因（按后端 HTTP status 映射，不信 kind）。 */
export type CallLogUpstreamTaskFailureReason =
  | 'invalid'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'unknown'

/** 单条上游任务查询判别联合：成功带任务快照；失败带分类原因，不吞成通用不可用。 */
export type CallLogUpstreamTaskOutcome =
  | { ok: true; task: CallLogUpstreamTask }
  | { ok: false; reason: CallLogUpstreamTaskFailureReason }

/** query-task 草稿；退款决策字段仅退款订单需要，其余留空。 */
export interface CallLogUpstreamTaskDraft {
  logId: string
  providerRequestId?: string
  decision?: CallLogRecoveryDecision
  amountMicrocredits?: number
  reason?: string
  idempotencyKey?: string
}

/** 批量查询逐条回执；成功时 `task` 有值，`error` 为后端稳定错误码。 */
export interface CallLogUpstreamTaskReceipt {
  logId: string
  taskId?: string
  task?: CallLogUpstreamTask
  error?: string
}

/** 批量查询部分成功回执；逐条成败如实展示。 */
export interface CallLogUpstreamTaskBatchResult {
  items: CallLogUpstreamTaskReceipt[]
}

/** 用户目录筛选（search 模糊匹配用户名 / 邮箱 / 显示名；空字段不下发）。 */
export interface AdminUserQuery {
  search?: string
  role?: string
  status?: string
  group?: string
  /** 推广人三态筛选：true=仅推广人，false=非推广人，undefined=不过滤。 */
  promoter?: boolean
  page?: number
  pageSize?: number
}

/**
 * 单用户推广人投影（后台详情推广人区消费；由注入端口提供，未接通返回 null）。
 * 数值保留端口原义：bps 为基点、佣金为微积分，视图不在此重算单价与账本。
 */
export interface AdminPromoterView {
  code: string
  rateBps: number
  enabled: boolean
  mode: string
  referredCount: number
  paidInviteeCount: number
  commissionCount: number
  totalCommissionMicrocredits: number
  /** 被邀请人订单本金聚合（读时投影，分；后端 identity 目录端口已脱敏，前端不造掩码）。 */
  rechargeAmountCents: number
}

/** 返佣策略快照（推广人资格联动语义的来源；未接通返回 null）。 */
export interface AffiliateSettingsView {
  enabled: boolean
  mode: string
  rateBps: number
}

/** 后台佣金列表查询（1-based；缺省由适配层归一到 1 / 默认页大小）。 */
export interface AdminAffiliateCommissionQuery {
  page?: number
  pageSize?: number
}

/** 推广资格判定视图（后端 `EligibilityView`；available=false 走既有 unavailable 空态）。 */
export interface AdminAffiliateEligibility {
  available: boolean
  enabled: boolean
  mode: string
  rateBps: number
}

/** 注册赠送 / 每日签到赠送策略快照（金额单位微积分；0 表示该赠送关闭）。 */
export interface AdminAffiliateBonusPolicy {
  signupBonusMicrocredits: number
  checkinBonusMicrocredits: number
}

/** 赠送策略读轴快照：策略文档 + CAS 修订号（revision=0 表示尚无持久化行）。 */
export interface AdminAffiliateBonusPolicySnapshot {
  policy: AdminAffiliateBonusPolicy
  revision: number
}

/** 登录日志筛选（复用 audit 台账；method/result 取自 metadata）。 */
export interface AdminLoginLogQuery {
  actorUserId?: string
  action?: string
  method?: string
  result?: string
  ip?: string
  keyword?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 邮件日志筛选（mail 能力包 logQuery；词表 status=sent/failed/skipped、purpose=login/change_email/reset_password/verify_email/test）。 */
export interface AdminEmailLogQuery {
  keyword?: string
  purpose?: string
  status?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/**
 * 支付订单列表筛选（admin 域查询；装配层映射为 payment 能力包 OrderQuery）。
 * 只映射后端真实存在且可筛选的字段，空值不下发。
 */
export interface AdminPaymentOrderQuery {
  status?: string
  keyword?: string
  provider?: string
  timeField?: 'created' | 'paid' | 'credited'
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 支付对账批次列表筛选（映射为 payment 能力包 ReconciliationQuery）。 */
export interface AdminPaymentReconciliationQuery {
  status?: string
  provider?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 支付对账明细筛选（映射为 payment 能力包 ReconciliationItemQuery；runId 走路径）。 */
export interface AdminPaymentReconciliationItemQuery {
  result?: ResultKind
  page?: number
  pageSize?: number
}

/** 支付手动对账回执投影（后端 `ReconcileReport` 的域自有形状）。 */
export interface AdminPaymentReconcileReport {
  day: string
  runId: string
  provider: string
  checked: number
  mismatched: number
  items: string[]
}

/** 支付订单查询 / 关单结果投影（后端 `PaymentOrder` 的域自有形状）。 */
export interface AdminPaymentOrderView {
  id: string
  userId: string
  productId: string
  productName: string
  provider: string
  providerOrderId: string
  tradeNo: string
  amountCents: number
  paidCents: number
  currency: string
  status: string
  creditedMicrocredits: number
  stockReserved: boolean
  idempotencyKey: string
  payUrl: string
  createdAt: string
  updatedAt: string
  paidAt: string
  creditedAt: string
  /** 退款事实：订单进入已退款终态的时间、执行退款的管理员与可选审计备注；未退款时为空串。 */
  refundedAt: string
  refundedBy: string
  refundReason: string
}

/**
 * 分类化失败事实：保留机器可读 kind 与后端 message / status / code，
 * 供域端口回执与导出异常携带（不用 null / boolean 含糊表达失败）。
 */
export interface AdminFailure {
  kind: string
  message: string
  status?: number
  code?: string
}

/** 手动对账写回执：成功携带真实对账摘要；失败保留分类化原因。 */
export type AdminPaymentReconcileResult =
  | { ok: true; report: AdminPaymentReconcileReport }
  | ({ ok: false } & AdminFailure)

/** 查单 / 关单回执：成功携带后端返回的真实订单视图；失败保留分类化原因。 */
export type AdminPaymentOrderResult =
  | { ok: true; order: AdminPaymentOrderView }
  | ({ ok: false } & AdminFailure)

/**
 * 新建 / 编辑用户分组草稿（管理员表单；camelCase，适配器翻译成 wire snake_case）。
 * 后端 `SaveGroup` 是全列 UPDATE：草稿必须带齐真实字段，不能以空默认覆盖徽章 / 排序 /
 * 单模型倍率覆盖。`channelIds` 仅在编辑态且成功读到现有显式授权时出现；缺省表示不改授权。
 */
export interface AdminUserGroupDraft {
  code: string
  name: string
  description: string
  badgeLabel: string
  badgeStyle: string
  sortOrder: number
  ratioBasisPoints: number
  pointsPerUsd: number
  pointsPerCny: number
  allChannels: boolean
  modelOverrides: GroupOverrideWire[]
  channelIds?: string[]
}

/**
 * 当前会话管理员投影（只读快照）。来源是应用装配层注入的身份会话，
 * 不新增后端端点；视图据此判定「正在编辑自己」的自我编辑限制（U2）。
 */
export interface AdminCurrentActor {
  userId: string
  role: string
}

/** 新建用户草稿（管理员表单；凭据由后台创建，不经过自助注册链路）。 */
export interface AdminUserDraft {
  username: string
  email: string
  phone: string
  password: string
  displayName: string
  role: string
  status: string
  userGroup: string
  isPromoter: boolean
}

/** 编辑用户草稿（目录字段；密码 / 邮箱改密改邮箱走自助链路，不在此表单）。 */
export interface AdminUserUpdateDraft {
  displayName: string
  role: string
  status: string
  userGroup: string
  isPromoter: boolean
}

/** 联邦绑定展示项（用户详情抽屉）。 */
export interface AdminUserIdentityBinding {
  provider: string
  subject: string
  providerUsername: string
  avatarUrl: string
}

/** 用户详情投影（概览 + 联邦绑定；不含账本 / 存储内部字段）。 */
export interface AdminUserDetailView {
  userId: string
  username: string
  email: string
  displayName: string
  role: string
  status: string
  userGroup: string
  isPromoter: boolean
  emailVerified: boolean
  phone: string
  createdAt: string
  lastLoginAt: string
  /** 主身份 provider（联邦绑定集合的第一来源；未绑定为空串）。 */
  provider: string
  identities: AdminUserIdentityBinding[]
}

/** 批量停用回执：成功停用与被跳过（自身 / 已停用等）的用户 id。 */
export interface AdminBulkDisableResult {
  disabled: string[]
  skipped: string[]
}

/** 公告写表单提交（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface AnnouncementWriteInput {
  title: string
  content: string
  imageResourceId: string
  level: string
  pinned: boolean
}

/** 横幅标题分段写表单（admin 域；样式字段可空，编辑保存时保留既有分段样式）。 */
export interface BannerTitleRunWrite {
  text: string
  font_size?: number
  font_weight?: string
  font_family?: string
  color?: string
}

/** 横幅写表单提交（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface BannerWriteInput {
  title: string
  titleRuns: BannerTitleRunWrite[]
  noticeType: string
  link: string
  status: string
  sortOrder: number
  startsAt: string | null
  endsAt: string | null
}

/** 渠道写表单提交（admin 域 camelCase；适配器翻译成 wire snake_case）。
 *  编辑时 apiKey / secretKey 留空表示保留旧凭证。 */
export interface ChannelWriteInput {
  name: string
  baseUrl: string
  apiFormat: string
  concurrencyLimit: number
  enabled: boolean
  proxyUrl: string
  models?: string[]
  headers?: Record<string, string>
  apiKey: string
  secretKey: string
  sortOrder?: number
}

/**
 * 渠道工作区行（admin 域自有投影，全部来自 `listChannels` 的 AdminRow）。
 * 凭证永不回显；`catalogProviderId` 为空表示手工新建。
 */
export interface AdminChannelRecord {
  id: string
  name: string
  baseUrl: string
  apiFormat: string
  concurrencyLimit: number
  proxyUrl: string
  catalogProviderId: string
  enabled: boolean
  sortOrder: number
  revision: number
  updatedAt: string
}

/** 渠道模型展示标签（与 channeladmin wire `ModelTag` 同形）。 */
export interface ChannelModelTag {
  text: string
  color: string
}

/**
 * 渠道模型工作区行（admin 域自有投影，来自 `listModels` / `listChannelModelsByChannel` 的 AdminRow）。
 * 价格档由 `listPriceTiers` 按模型另行读取，不在本行伪造。
 */
export interface AdminChannelModelRecord {
  id: string
  channelId: string
  channelName: string
  channelEnabled: boolean
  modelKey: string
  providerModelKey: string
  displayName: string
  channelLabel: string
  tags: ChannelModelTag[]
  description: string
  icon: string
  capability: string
  protocol: string
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  cacheWriteTokenPriceMicrocredits: number
  priceConfigured: boolean
  capabilityConfig: Record<string, unknown>
  /** 以下字段来自快照投影扩列；旧后端投影未携带时缺省，不伪造默认事实。 */
  priceVersion?: number
  priceCurrency?: string
  capabilityVersion?: number
  catalogModelKey?: string
  referenceVideoBilling?: string
  enabled: boolean
  sortOrder: number
  revision: number
  updatedAt: string
}

/** 价格档选择器（与后端 `PriceTierSelector` 同形，键为 snake_case）。 */
export interface AdminPriceTierSelector {
  resolution?: string
  video_seconds?: number
  provider_model_key?: string
  billing_mode?: string
  reference_video?: boolean
  reference_seconds?: number
  attributes?: Record<string, unknown>
}

/** 规格价格档（admin 域自有投影；`selector` 为后端声明的选择器对象，`selectorKey` 为后端归一化键）。 */
export interface AdminPriceTierRecord {
  id: string
  channelModelId: string
  selectorKey: string
  selector: AdminPriceTierSelector
  resolution: string
  videoSeconds: number
  providerModelKey: string
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  cacheWriteTokenPriceMicrocredits: number
  costUnitPriceMicrocredits: number
  costInputTokenPriceMicrocredits: number
  costOutputTokenPriceMicrocredits: number
  costCachedTokenPriceMicrocredits: number
  costCacheWriteTokenPriceMicrocredits: number
  costConfigured: boolean
  tokenPriceRulesEnabled: boolean
  tokenPriceRules: Record<string, unknown> | null
  referenceVideoUnitPriceMicrocredits: number
  referenceVideoOutputTokenPriceMicrocredits: number
  priceConfigured: boolean
  enabled: boolean
  priceVersion: number
}

/** 批量改价补丁：只下发显式提供的价格列。 */
export interface AdminChannelPricePatch {
  unitPriceMicrocredits?: number
  inputTokenPriceMicrocredits?: number
  outputTokenPriceMicrocredits?: number
}

/** 批量写操作回执：成功携带真实受影响行数，失败携带机器可读 kind。 */
export type AdminBatchResult =
  | { ok: true; updated: number }
  | { ok: false; kind: string; message: string }


/** 渠道模型写表单提交（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface ChannelModelWriteInput {
  channelId: string
  modelKey: string
  providerModelKey: string
  displayName: string
  channelLabel: string
  tags: ChannelModelTag[]
  description: string
  sortOrder: number
  icon: string
  capability: string
  protocol: string
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  cacheWriteTokenPriceMicrocredits: number
  priceConfigured: boolean
  capabilityConfig: Record<string, unknown>
  enabled: boolean
  /** 售价币种；缺省由后端按 `credits` 落库，旧表单可不传。 */
  priceCurrency?: string
  /** 能力规格版本；0 表示跟随能力规格自身 version。 */
  capabilityVersion?: number
  /** 目录模型标识（目录同步来源），手工新建为空。 */
  catalogModelKey?: string
  /** 参考视频计费标记（wire 字符串：`'true'` 开启，空串关闭）。 */
  referenceVideoBilling?: string
}

/**
 * 逻辑模型目录写草稿（admin 域，字段与 capabilities/logicalmodel 写 input 同 camelCase，
 * 装配层薄转发不再翻译；后端为全列更新，草稿须带齐真实字段）。
 */
export interface LogicalModelDraft {
  code: string
  name: string
  icon: string
  description: string
  capability: string
  enabled: boolean
  sortOrder: number
  pricePolicy: string
  billingMode: string
  unitPriceMicrocredits?: number
  inputTokenPriceMicrocredits?: number
  outputTokenPriceMicrocredits?: number
  cachedTokenPriceMicrocredits?: number
  cacheWriteTokenPriceMicrocredits?: number
}

export interface LogicalSimulationIntent {
  capability: string
  operation: string
  input: Record<string, number>
}

export interface LogicalSimulationCandidate {
  routeId: string
  channelModelId: string
  channelId: string
  enabled: boolean
  priority: number
  weight: number
  channelEnabled: boolean
  channelModelEnabled: boolean
  capabilityConfig: unknown
  inPool: boolean
  matched: boolean
  selected: boolean
  reasons: string[]
}

export interface LogicalSimulationResult {
  modelId: string
  capability: string
  operation: string
  productMatch: boolean
  productMatchReasons: string[]
  selectedRouteId: string
  candidates: LogicalSimulationCandidate[]
  errorCategory: string
}

/** 发布 revision 草稿（能力规格 / 默认选项为结构化 JSON 对象，提交时不二次字符串化）。 */
export interface LogicalRevisionDraft {
  capabilitySpec: unknown
  defaultOptions: unknown
}

/** 逻辑模型路由写草稿；id 缺省即新建。 */
export interface LogicalRouteDraft {
  id?: string
  logicalModelRevisionId: string
  channelModelId: string
  enabled: boolean
  priority: number
  weight: number
}

/** 逻辑模型价格 SKU 写草稿；id 缺省即新建，价格字段为 microcredits。 */
export interface LogicalPriceSKUDraft {
  id?: string
  logicalModelRevisionId: string
  code: string
  name: string
  selectorKey: string
  selector: Record<string, unknown>
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  priority: number
  enabled: boolean
}

/**
 * 逻辑模型后台详情视图（装配层从 wire snake_case DTO 翻译，供编辑表单预填）。
 * `revision` 缺省表示模型尚无已发布版本；routes / priceSkus 恒为数组不需要可选判空。
 * 可用性投影字段（routeAvailable / routeError / capabilitySourceError）来自后端同一遍投影，
 * 装配层原样搬运，不二次判定。
 */
export interface LogicalModelDetailView {
  model: {
    id: string
    code: string
    name: string
    icon: string
    description: string
    capability: string
    enabled: boolean
    sortOrder: number
    pricePolicy: string
    billingMode: string
    unitPriceMicrocredits: number
    inputTokenPriceMicrocredits: number
    outputTokenPriceMicrocredits: number
    cachedTokenPriceMicrocredits: number
    cacheWriteTokenPriceMicrocredits: number
    revisionSequence: number
    activeRevisionId: string
    updatedAt: string
  }
  revision?: {
    id: string
    version: number
    capabilitySpec: unknown
    defaultOptions: unknown
  }
  routeAvailable: boolean
  routeError: string
  capabilitySourceError: string
  routes: Array<{
    id: string
    revisionId: string
    channelModelId: string
    channelId: string
    enabled: boolean
    priority: number
    weight: number
    channelEnabled: boolean
    channelModelEnabled: boolean
    capabilityConflict: boolean
    reason: string
  }>
  priceSkus: Array<{
    id: string
    code: string
    name: string
    selectorKey: string
    selector: unknown
    billingMode: string
    unitPrice: number
    inputPrice: number
    outputPrice: number
    cachedPrice: number
    priority: number
    enabled: boolean
  }>
}

/**
 * 系统默认模型槽位（logicalmodel `/admin/model-defaults?scope=system` 行的域投影）。
 * `modelId` 为空串表示该槽位未设置任何默认；`revision` 是该行的 CAS 水位（未设置过为 0）。
 */
export interface AdminModelDefaultSlot {
  capability: string
  modelId: string
  revision: number
}

/**
 * 可指派给默认槽位的模型候选（logicalmodel 后台模型投影的域投影）。
 * `enabled` 由视图层过滤：停用模型不出现在可选列表，但仍用于回显已有默认的名字。
 */
export interface AdminModelDefaultOption {
  id: string
  code: string
  name: string
  capability: string
  enabled: boolean
}

/**
 * 系统默认模型读轴结果：已存默认行 + 后台模型候选。
 * 槽位轴（哪些 capability 需要展示）由 model 层从两者派生，适配器只做 wire 翻译、不另写槽位清单。
 */
export interface AdminModelDefaultsView {
  defaults: AdminModelDefaultSlot[]
  options: AdminModelDefaultOption[]
}

export type AdminDataStatus = 'loading' | 'ready' | 'unavailable'
/** 单订单核对草稿（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface BillingResolveDraft {
  orderId: string
  action: 'settle' | 'refund'
  amountMicrocredits: number
  note?: string
}

/** 批量核对逐条失败项（域投影；失败原因如实展示，不掩盖）。 */
export interface BillingBulkResolveFailure {
  orderId: string
  message: string
}

/** 批量核对汇总（域投影：成功 / 分类计数 / 逐条失败原因）。 */
export interface BillingBulkResolveResult {
  resolved: number
  settled: number
  refunded: number
  failedCount: number
  skipped: number
  failed: BillingBulkResolveFailure[]
}

/** 新建兑换码批次草稿（管理员表单；有效期为可选 RFC3339 UTC 字符串，缺省不过期）。 */
export interface RedeemBatchDraft {
  microcredits: number
  count: number
  note?: string
  expiresAt?: string
}

/** 新建批次写回执：成功携带一次性明文码清单与批次有效期（关闭后不可回显、不落列表）。 */
export type RedeemBatchCreateResult =
  | { ok: true; key: string; revision: number | null; codes: string[]; expiresAt: string }
  | { ok: false; kind: string; message: string }

/** 渠道配置文件导入回执：逐渠道成败与计数如实返回。 */
export type ChannelConfigImportResult =
  | { ok: true; created: string[]; updated: string[]; savedModels: number; savedTiers: number; errors: string[] }
  | { ok: false; kind: string; message: string }

/**
 * 协议目录只读类型：复用 `@/capabilities/protocol` 的 wire 合同形状（仅 type，不引入实现）。
 * 域端口与 UI 只消费这些形状；真实 IO 由 app 装配层注入的适配器提供。
 */
export type {
  ProtocolCapabilitySpecDTO,
  ProtocolFieldSpecDTO,
  ProtocolListQuery,
  ProtocolMetadataDTO,
} from '@/capabilities/protocol'

/**
 * 存储配额策略类型：复用 `@/capabilities/storage-quota` 合同形状（仅 type，不引入实现）。
 * 域端口与 UI 只消费这些形状；真实 IO 由 app 装配层注入的适配器提供。
 */
export type {
  StorageQuotaPolicy as AdminStorageQuotaPolicy,
  StorageQuotaPolicyOverride as AdminStorageQuotaPolicyOverride,
  StorageQuotaPolicyPlan as AdminStorageQuotaPolicyPlan,
  StorageQuotaPolicySnapshot as AdminStorageQuotaPolicySnapshot,
} from '@/capabilities/storage-quota'

/**
 * 任务运行策略类型：复用 `@/capabilities/task` 的 `task.policy` 合同形状（仅 type，不引入实现）。
 * 域端口与 UI 只消费这些形状；真实 IO 由 app 装配层注入的适配器提供。
 */
export type {
  TaskPolicy as AdminTaskPolicy,
  TaskPolicyFieldKey as AdminTaskPolicyFieldKey,
  TaskPolicySnapshot as AdminTaskPolicySnapshot,
} from '@/capabilities/task'

/**
 * 身份运行策略类型：复用 `@/capabilities/identity` 的 `identity.policy` 合同形状（仅 type，不引入实现）。
 * 域端口与 UI 只消费这些形状；真实 IO 由 app 装配层注入的适配器提供。
 */
export type {
  IdentityPolicy as AdminIdentityPolicy,
  IdentityPolicyFieldKey as AdminIdentityPolicyFieldKey,
  IdentityPolicySnapshot as AdminIdentityPolicySnapshot,
} from '@/capabilities/identity'

/**
 * 资产运行策略类型：复用 `@/capabilities/assets` 的 `assets.policy` 合同形状（仅 type，不引入实现）。
 * `recycleBinRetentionDays` 为 `number | null`（null = 不下发该叶子，后端按默认填充）；
 * 域端口与 UI 只消费这些形状；真实 IO 由 app 装配层注入的适配器提供。
 */
export type {
  AssetsPolicy as AdminAssetsPolicy,
  AssetsPolicyFieldKey as AdminAssetsPolicyFieldKey,
  AssetsPolicySnapshot as AdminAssetsPolicySnapshot,
} from '@/capabilities/assets'

export interface AdminUserCreditAccountView {
  userId: string
  availableMicrocredits: number
  reservedMicrocredits: number
}
export interface AdminUserLedgerEntryView {
  id: string
  userId: string
  entryType: string
  amountMicrocredits: number
  availableAfterMicrocredits: number
  reservedAfterMicrocredits: number
  memo: string
  createdAt: string
}
export interface AdminUserLedgerPageView {
  entries: AdminUserLedgerEntryView[]
  total: number
  page: number
  pageSize: number
}
export interface AdminUserTaskItemView {
  id: string
  type: string
  capability: string
  status: string
  stage: string
  progress: number
  model: string
  error: string
  createdAt: string
  updatedAt: string
}
export interface AdminUserTaskPageView {
  items: AdminUserTaskItemView[]
  total: number
  page: number
  pageSize: number
}
export interface AdminUserAuditEntryView {
  id: string
  actorUserId: string
  action: string
  targetType: string
  targetId: string
  summary: string
  reason: string
  createdAt: string
}
export interface AdminUserAuditPageView {
  entries: AdminUserAuditEntryView[]
  total: number
}

// ---------------------------------------------------------------------------
// 支付渠道配置管理面（P1a；域 camelCase 投影，由装配层翻译 wire）
// ---------------------------------------------------------------------------

/** 一条渠道配置字段声明 + 脱敏值；字段清单唯一真源是后端 catalog 的 fields。 */
export interface AdminPaymentChannelField {
  name: string
  /** text | password | textarea | select | tags-multiselect */
  type: string
  secret: boolean
  required: boolean
  default?: string
  options?: string[]
  value?: string
  configured: boolean
}

export interface AdminPaymentChannelCapabilities {
  queryOrder: boolean
  closeOrder: boolean
  tradeBill: boolean
}

export interface AdminPaymentChannelCatalog {
  id: string
  label: string
  icon: string
  checkoutMode: string
  checkoutModeOptions: string[]
  capabilities: AdminPaymentChannelCapabilities
  capabilitiesByVersion: Record<string, AdminPaymentChannelCapabilities>
  settlementCurrencies: string[]
  identityFields: string[]
  expiryPolicy: { defaultMinutes: number; minMinutes: number; maxMinutes: number }
  fields: AdminPaymentChannelField[]
  paymentMethods: Record<string, string>
  methodsField: string
}

/** 一个渠道的脱敏当前配置（status 为后端 plain string 下发，前端不另立窄联合词表）。 */
export interface AdminPaymentChannelConfig {
  channelId: string
  enabled: boolean
  version: number
  closeAfterMinutes: number
  fields: AdminPaymentChannelField[]
  status: string
  updatedAt: string
  updatedBy: string
}

/** 保存新版本配置；secret 字段空串表示保留既有密封值。 */
export interface AdminPaymentChannelWrite {
  enabled: boolean
  closeAfterMinutes: number
  values: Record<string, string>
}

export interface AdminPaymentProbeResult {
  ok: boolean
  message: string
}

/** 单币种 / 汇率设置；`usdCnyRateMicros` 为定点微比率（1_000_000 = 1 USD 兑 1 CNY）。 */
export interface AdminPaymentSettings {
  defaultCurrency: string
  usdCnyRateMicros: number
  updatedAt: string
  updatedBy: string
}

export interface AdminPaymentSettingsWrite {
  defaultCurrency: string
  usdCnyRateMicros: number
}

/** 充值商品目录筛选（映射为 payment 能力包 ProductQuery；`active` 缺省不过滤上下架）。 */
export interface AdminPaymentProductQuery {
  keyword?: string
  active?: boolean
  page?: number
  pageSize?: number
}

/** 充值商品（后端读写共用同一 DTO；域投影由装配层字段改名）。 */
export interface AdminPaymentProduct {
  id: string
  name: string
  kind: string
  microcredits: number
  priceCents: number
  currency: string
  stock: number
  active: boolean
  storageBytes: number
  storageDays: number
  perUserLimit: number
  durationMode: 'days' | 'permanent'
}

/** 跨用户账本流水筛选（映射为 billing 能力包 LedgerQuery）。 */
export interface AdminLedgerQuery {
  user?: string
  entryType?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 兑换批次列表筛选（映射为 billing 能力包 RedeemBatchQuery）。 */
export interface AdminRedeemBatchQuery {
  status?: string
  keyword?: string
  page?: number
  pageSize?: number
}

/** 兑换单码列表筛选（映射为 billing 能力包 RedeemCodeQuery）。 */
export interface AdminRedeemCodeQuery {
  status?: string
  keyword?: string
  page?: number
  pageSize?: number
}

/** 账单订单列表筛选（映射为 billing 能力包 OrderQuery）。 */
export interface AdminBillingOrderQuery {
  user?: string
  capability?: string
  status?: string
  keyword?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 成本/利润概览筛选（映射为 billing 能力包 OrderMetricsQuery；空值不下发）。 */
export interface AdminOrderMetricsQuery {
  capability?: string
  from?: string
  to?: string
}

/** 成本/利润聚合桶（total 或某 capability 分组）；金额单位微积分，BPS 为万分比。 */
export interface AdminOrderMetricsBucket {
  orders: number
  settledOrders: number
  revenueMicrocredits: number
  knownCostOrders: number
  unknownCostOrders: number
  costMicrocredits: number
  profitMicrocredits: number
  profitMarginBps: number
  costCoverageBps: number
}

/** 按 capability 分组的聚合桶。 */
export interface AdminOrderMetricsGroup {
  capability: string
  bucket: AdminOrderMetricsBucket
}

/** 成本/利润概览：total 桶 + 按 capability 分组明细；未知成本订单不计入成本/利润合计。 */
export interface AdminOrderMetrics {
  total: AdminOrderMetricsBucket
  groups: AdminOrderMetricsGroup[]
}

/** 活跃指标单周期（DAU / WAU / MAU 同形）；rateBps 为 null 表示上期为 0，不造 0%。 */
export interface AdminActivityPeriod {
  current: number
  previous: number
  delta: number
  rateBps: number | null
}

/** 单日趋势：当日去重登录活跃用户数 + 登录次数；无数据日显式为 0。 */
export interface AdminActivityTrendDay {
  day: string
  activeUsers: number
  logins: number
}

/**
 * 概览活跃指标：口径为登录活跃（登录成功 / 创建会话的独立用户，UTC 自然日），
 * 不含任务 / 画布 / Agent 业务活跃；scope 为后端口径标识（固定 login_active）。
 */
export interface AdminActivityMetrics {
  asOf: string
  scope: string
  windowDays: number
  dau: AdminActivityPeriod
  wau: AdminActivityPeriod
  mau: AdminActivityPeriod
  trend: AdminActivityTrendDay[]
}

/**
 * 系统性能快照类型：复用 `@/capabilities/observability` 合同形状（仅 type，不引入实现）。
 * 快照字段的唯一真源是后端 `capability/observability/api`，域内不再复制一份字段元数据。
 */
export type {
  AdminBuildSummary,
  AdminDatabaseStats,
  AdminPerformanceSnapshot,
  AdminProcessRuntime,
  AdminProcessSnapshot,
  AdminRedisStats,
}

/**
 * 系统性能完整快照读取回执：503 时携带后端 wire code（如
 * `observability.database.unavailable`）供页面说明哪条上游不可用，
 * 不用零值快照冒充健康。
 */
export type AdminPerformanceSnapshotResult =
  | { ok: true; snapshot: AdminPerformanceSnapshot }
  | ({ ok: false } & AdminFailure)

/**
 * 反馈类型：复用 `@/capabilities/feedback` 合同形状（仅 type，不引入实现）。
 * 行字段唯一真源是后端 `capability/feedback/api`。
 */
export type { AdminFeedbackRow, AdminFeedbackPage }

/** 管理端反馈列表筛选；status / kind / keyword 为 null 即不过滤（空串同样不下发）。keyword 命中 title/content/contact。 */
export interface AdminFeedbackQuery {
  page: number
  pageSize: number
  status: string | null
  kind: string | null
  keyword: string | null
}

/** 反馈处置草稿（管理员表单）：新状态 + 内部备注 + 可见回复；空字符串表示显式清空对应字段。 */
export interface AdminFeedbackHandleDraft {
  status: string
  note: string
  reply: string
}

/** 反馈处置回执：成功携带后端返回的整行（硬删除 204 无行，可缺省）；失败保留分类化原因。 */
export type AdminFeedbackHandleResult =
  | { ok: true; row?: AdminFeedbackRow }
  | ({ ok: false } & AdminFailure)

// ---------------------------------------------------------------------------
// 服务商目录向导（providercatalog 能力包；域 camelCase 投影，由装配层翻译 wire）
// ---------------------------------------------------------------------------

/** 目录来源：后端 live / cache / unavailable / disabled 原样透传。 */
export type AdminProviderCatalogSource = 'live' | 'cache' | 'unavailable' | 'disabled'

/** 分类化失败语义（与能力包 ProviderCatalogError.kind 一一对应）。 */
export type AdminProviderCatalogFailureKind =
  | 'forbidden'
  | 'invalid_input'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'invalid_credentials'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface AdminProviderCatalogFailure {
  kind: AdminProviderCatalogFailureKind
  status: number
  code: string
  message: string
}

export interface AdminProviderCatalogTag {
  id: string
  label: string
  tone: string
}

export interface AdminProviderCatalogPriceTier {
  selector: PriceTierSelectorWire
  billingMode: string
  costUnitMicrocredits: number
  costInputMicrocredits: number
  costOutputMicrocredits: number
  costCachedMicrocredits: number
  costCacheWriteMicrocredits: number
}

export interface AdminProviderCatalogModel {
  modelKey: string
  providerModelKey: string
  displayName: string
  capability: string
  protocol: string
  description: string
  icon: string
  supported: boolean
  unsupportedReason: string
  priceTiers: AdminProviderCatalogPriceTier[]
}

export interface AdminProviderCatalogKeyGuide {
  url: string
  steps: string[]
  keyPattern: string
  promo: string
}

export interface AdminProviderCatalogProvider {
  id: string
  name: string
  tags: string[]
  logo: string
  summary: string
  website: string
  startsAt: string
  endsAt: string
  permanent: boolean
  baseUrl: string
  keyGuide: AdminProviderCatalogKeyGuide
  models: AdminProviderCatalogModel[]
  installedCount: number
}

export interface AdminProviderCatalogView {
  source: AdminProviderCatalogSource
  notice: string
  updatedAt: string
  fetchedAt: string
  tags: AdminProviderCatalogTag[]
  providers: AdminProviderCatalogProvider[]
}

export interface AdminProviderCatalogVerifyResult {
  upstreamModelCount: number
  availableModels: string[]
  missingModels: string[]
}

export interface AdminProviderCatalogInstallDraft {
  name: string
  apiKey: string
  markupPercent: number
  models: Array<{ modelKey: string; markupPercent: number | null }>
  enabled: boolean
}

export interface AdminProviderCatalogInstallReceipt {
  channelId: string
  channelName: string
  installedModelCount: number
}

/** 目录读轴回执：成功携带真实目录视图（含 unavailable / disabled 来源），失败保留分类化原因。 */
export type AdminProviderCatalogLoadResult =
  | { ok: true; catalog: AdminProviderCatalogView }
  | ({ ok: false } & AdminProviderCatalogFailure)

/** Key 校验回执：失败如实分类，不用 null / boolean 含糊表达通过。 */
export type AdminProviderCatalogVerifyOutcome =
  | { ok: true; result: AdminProviderCatalogVerifyResult }
  | ({ ok: false } & AdminProviderCatalogFailure)

/** 一键安装回执：成功携带服务端 channel_id / channel_name / installed_model_count。 */
export type AdminProviderCatalogInstallOutcome =
  | { ok: true; receipt: AdminProviderCatalogInstallReceipt }
  | ({ ok: false } & AdminProviderCatalogFailure)

export type AdminSkillScope = 'system' | 'marketplace' | 'user'
export type AdminSkillStatus = 'draft' | 'published' | 'disabled'
export type AdminSkillDefaultScope = 'global' | 'canvas' | 'drama' | 'platform'

export interface AdminSkillQuery {
  keyword?: string
  status?: AdminSkillStatus
  scope?: AdminSkillScope
  tag?: string
  page?: number
  pageSize?: number
}

export interface AdminSkillFile {
  id: string
  skillId: string
  versionId: string
  path: string
  content: string
  mimeType: string
  sizeBytes: number
  createdAt: string
  updatedAt: string
}

export interface AdminSkillFileInput {
  path: string
  content: string
  mimeType?: string
}

export interface AdminSkillVersion {
  id: string
  skillId: string
  versionLabel: string
  summary: string
  createdBy: string
  createdAt: string
}

export interface AdminSkillSummary {
  id: string
  slug: string
  ownerUserId: string
  scope: AdminSkillScope
  name: string
  summary: string
  status: AdminSkillStatus
  tags: string[]
  iconResourceId: string
  categoryId: string
  currentVersionId: string
  versionLabel: string
  fileCount: number
  totalBytes: number
  revision: number
  createdAt: string
  updatedAt: string
}

export interface AdminSkillDetail extends AdminSkillSummary {
  versions: AdminSkillVersion[]
  files: AdminSkillFile[]
}

export interface AdminSkillFilesResult {
  skillId: string
  versionId: string
  versionLabel: string
  revision: number
  fileCount: number
  totalBytes: number
  files: AdminSkillFile[]
}

export interface AdminSkillUpdateDraft {
  name?: string
  summary?: string
  tags?: string[]
  iconResourceId?: string
  categoryId?: string
  expectedRevision?: number
}

export interface AdminSkillSaveFilesDraft {
  baseVersionId: string
  versionLabel?: string
  summary?: string
  files: AdminSkillFileInput[]
}

export interface AdminSkillCurationRoot {
  id: string
  rootTag: string
  label: string
  icon: string
  sortOrder: number
  enabled: boolean
}

export interface AdminSkillCurationCategory {
  id: string
  rootTag: string
  name: string
  sortOrder: number
  enabled: boolean
}

export interface AdminSkillCurationAssignment {
  skillId: string
  rootTag: string
  categoryId: string
}

export interface AdminSkillCurationSnapshot {
  revision: number
  roots: AdminSkillCurationRoot[]
  categories: AdminSkillCurationCategory[]
  assignments: AdminSkillCurationAssignment[]
  updatedBy: string
  updatedAt: string
}

export interface AdminSkillCurationUpdateDraft {
  expectedRevision: number
  roots: AdminSkillCurationRoot[]
  categories: AdminSkillCurationCategory[]
  assignments: AdminSkillCurationAssignment[]
}

export interface AdminAgentSkillDefaultItem {
  scope: AdminSkillDefaultScope | string
  skillId: string
  versionId: string
  sortOrder: number
  enabled: boolean
  revision: number
  updatedBy: string
  updatedAt: string
  skillName: string
  skillStatus: AdminSkillStatus | string
  fileCount: number
  totalBytes: number
  estimatedTokens: number
  dangling: boolean
}

export interface AdminAgentSkillDefaultInput {
  skillId: string
  versionId?: string
  sortOrder: number
  enabled: boolean
}

export interface AdminAgentSkillDefaultsSnapshot {
  scope: AdminSkillDefaultScope | string
  revision: number
  items: AdminAgentSkillDefaultItem[]
  totalBytes: number
  estimatedTokens: number
  danglingCount: number
  updatedBy: string
  updatedAt: string
}

export interface AdminAgentSkillDefaultsUpdateDraft {
  scope: AdminSkillDefaultScope | string
  expectedRevision: number
  items: AdminAgentSkillDefaultInput[]
}

export type AdminSkillDetailResult =
  | { ok: true; detail: AdminSkillDetail }
  | ({ ok: false } & AdminFailure)

export type AdminSkillSummaryResult =
  | { ok: true; item: AdminSkillSummary }
  | ({ ok: false } & AdminFailure)

export type AdminSkillFilesSaveResult =
  | { ok: true; result: AdminSkillFilesResult }
  | ({ ok: false } & AdminFailure)

export type AdminSkillCurationResult =
  | { ok: true; snapshot: AdminSkillCurationSnapshot }
  | ({ ok: false } & AdminFailure)

export type AdminAgentSkillDefaultsResult =
  | { ok: true; snapshot: AdminAgentSkillDefaultsSnapshot }
  | ({ ok: false } & AdminFailure)
