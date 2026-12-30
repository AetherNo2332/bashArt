/**
 * channeladmin 能力包 wire 合同（后台渠道 / 渠道模型 / 规格价格档 / 调用日志 / 配置导入导出）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/channeladmin/api/contract.go`）；本文件以 `*Wire`
 *   别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端错误分类与稳定回执错误码；
 * - 安全口径：日志只持久化元数据与脱敏后的错误摘要，前端不接收、不展示请求 / 响应报文。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  ApiCallLog as ApiCallLogWire,
  CallLogOperation as CallLogOperationWire,
  CallLogAnalytics as CallLogAnalyticsWire,
  CallLogFailureStat as CallLogFailureStatWire,
  CallLogAnalyticsKPI as CallLogKpiWire,
  CallLogModelStat as CallLogModelStatWire,
  CallLogTrendPoint as CallLogTrendPointWire,
  CallLogUserStat as CallLogUserStatWire,
  ChannelModelHealthSnapshot as AdminChannelModelHealthWire,
  CallLogMediaRecoveryBatchItem as CallLogMediaRecoveryBatchItemWire,
  CallLogMediaRecoveryBatchRequest as CallLogMediaRecoveryBatchRequestWire,
  CallLogMediaRecoveryBatchResult as CallLogMediaRecoveryBatchResultWire,
  CallLogMediaRecoveryReceipt as CallLogMediaRecoveryReceiptWire,
  CallLogMediaRecoveryRequest as CallLogMediaRecoveryRequestWire,
  CallLogMediaRecoveryResult as CallLogMediaRecoveryResultWire,
  CallLogPage as CallLogPageWire,
  CallLogQuery as CallLogQueryWire,
  CallLogQueryTaskBatchItem as CallLogQueryTaskBatchItemWire,
  CallLogQueryTaskBatchReceipt as CallLogQueryTaskBatchReceiptWire,
  CallLogQueryTaskBatchRequest as CallLogQueryTaskBatchRequestWire,
  CallLogQueryTaskBatchResult as CallLogQueryTaskBatchResultWire,
  CallLogQueryUpstreamRequest as CallLogQueryUpstreamRequestWire,
  CallLogQueryUpstreamResource as CallLogQueryUpstreamResourceWire,
  CallLogQueryUpstreamResult as CallLogQueryUpstreamResultWire,
  CallLogRecoverByURLRequest as CallLogRecoverByURLRequestWire,
  CallLogStats as CallLogStatsWire,
  Channel as ChannelWire,
  ChannelHealthSnapshot as ChannelHealthSnapshotWire,
  ChannelModel as ChannelModelWire,
  ChannelModelBatchRepriceRequest as ChannelModelBatchRepriceRequestWire,
  ChannelModelBatchResult as ChannelModelBatchResultWire,
  ChannelModelRow as ChannelModelRowWire,
  ChannelModelWrite as ChannelModelWriteWire,
  ChannelTransferChannel as ChannelTransferChannelWire,
  ChannelTransferFile as ChannelTransferFileWire,
  ChannelTransferModel as ChannelTransferModelWire,
  ChannelTransferResult as ChannelTransferResultWire,
  ChannelTransferTier as ChannelTransferTierWire,
  ChannelWrite as ChannelWriteWire,
  ModelTag as ModelTagWire,
  PriceTier as PriceTierWire,
  PriceTierSelector as PriceTierSelectorWire,
  ProbeResult as ProbeResultWire,
  RecentCallFailure as RecentCallFailureWire,
  UpstreamModelCandidate as UpstreamModelCandidateWire,
} from './generated/contracts'

export { CALL_LOG_OPERATIONS } from './generated/contracts'

export type {
  AdminChannelModelHealthWire,
  ApiCallLogWire,
  CallLogOperationWire,
  CallLogAnalyticsWire,
  CallLogFailureStatWire,
  CallLogKpiWire,
  CallLogModelStatWire,
  CallLogTrendPointWire,
  CallLogUserStatWire,
  CallLogMediaRecoveryBatchItemWire,
  CallLogMediaRecoveryBatchRequestWire,
  CallLogMediaRecoveryBatchResultWire,
  CallLogMediaRecoveryReceiptWire,
  CallLogMediaRecoveryRequestWire,
  CallLogMediaRecoveryResultWire,
  CallLogPageWire,
  CallLogQueryWire,
  CallLogQueryTaskBatchItemWire,
  CallLogQueryTaskBatchReceiptWire,
  CallLogQueryTaskBatchRequestWire,
  CallLogQueryTaskBatchResultWire,
  CallLogQueryUpstreamRequestWire,
  CallLogQueryUpstreamResourceWire,
  CallLogQueryUpstreamResultWire,
  CallLogRecoverByURLRequestWire,
  CallLogStatsWire,
  ChannelWire,
  ChannelHealthSnapshotWire,
  ChannelModelWire,
  ChannelModelBatchRepriceRequestWire,
  ChannelModelBatchResultWire,
  ChannelModelRowWire,
  ChannelModelWriteWire,
  ChannelTransferChannelWire,
  ChannelTransferFileWire,
  ChannelTransferModelWire,
  ChannelTransferResultWire,
  ChannelTransferTierWire,
  ChannelWriteWire,
  ModelTagWire,
  PriceTierWire,
  PriceTierSelectorWire,
  ProbeResultWire,
  RecentCallFailureWire,
  UpstreamModelCandidateWire,
}

// ---------------------------------------------------------------------------
// 标签 / 选择器 / 能力配置
// ---------------------------------------------------------------------------

/** 模型展示标签：自由文本加可选颜色键（与后端 `ModelTag` 同形）。 */
export type ChannelModelTagDTO = ModelTagWire

/** 价格档选择器（生成物 `PriceTierSelector`）；空字段省略不下发。 */
export type PriceTierSelectorDTO = PriceTierSelectorWire

/** 上游能力配置快照：后端以 `json.RawMessage` 透传，前端不解释结构。 */
export type CapabilityConfigDTO = Record<string, unknown>

// ---------------------------------------------------------------------------
// 渠道 / 模型 / 健康 / 上游候选
// ---------------------------------------------------------------------------

/** 后台渠道行（`GET /admin/channels`），不含凭证字段。 */
export type AdminChannelDTO = ChannelWire

/** 跨渠道模型聚合行（`GET /admin/channel-models/snapshot`）。 */
export type AdminChannelModelDTO = ChannelModelRowWire

/** 声明式规格价格档（`GET /admin/price-tiers?channel_model_id=...`）；成本腿与 cost_configured 由 wire 携带。 */
/** 价格档投影；时间戳为后端只读列，前端读写面均不携带。 */
export type AdminPriceTierDTO = Omit<PriceTierWire, 'created_at' | 'updated_at'>

/** 批量改价补丁：仅显式下发的列被更新，其余列保持不变（后端 nil 语义）。 */
export type ChannelModelPricePatchDTO = Omit<ChannelModelBatchRepriceRequestWire, 'ids'>

/** 批量操作回执：真实受影响行数。 */
export type ChannelModelBatchResultDTO = ChannelModelBatchResultWire

/**
 * 渠道写表单 wire 形状（对齐后端 `ChannelWrite`）。
 * 编辑时 `api_key` / `secret_key` 留空表示保留旧凭证（后端 merge 语义）；
 * 密钥永不在展示 DTO 中回显。
 */
export type ChannelWriteDTO = ChannelWriteWire

/** 模型写表单 wire 形状（对齐后端 `ChannelModelWrite`；不含 id / revision / 时间戳 / 版本号只读列）。 */
export type ChannelModelWriteDTO = ChannelModelWriteWire

/** 单条近期失败记录。 */
export type AdminRecentFailureDTO = RecentCallFailureWire

/** 渠道健康汇总行（`GET /admin/channel-health`），按读时聚合，无后台轮询。 */
export type AdminChannelHealthDTO = ChannelHealthSnapshotWire

/** 模型级健康快照（`GET /admin/channel-models/health`）；成功率 omitempty，recent_results 以 newest first 排列。 */
export type AdminChannelModelHealthDTO = AdminChannelModelHealthWire

/** 上游模型候选（`POST /admin/channels/{id}/upstream-fetch`）。 */
export type UpstreamCandidateDTO = UpstreamModelCandidateWire

/** 上游连接 / 模型探测结果（`POST /admin/channel-models/{id}/probe`）。 */
export type ProbeResultDTO = ProbeResultWire

// ---------------------------------------------------------------------------
// 调用日志读轴 DTO
// ---------------------------------------------------------------------------

/** 一条脱敏后的上游调用记录（后端 `ApiCallLog`）；可空 / 可选字段按 wire omitempty 口径。 */
export type CallLogRecord = ApiCallLogWire

/** 分页回执（后端 `CallLogPage`）。 */
export type CallLogPage = CallLogPageWire

/** 聚合统计（后端 `CallLogStats`）。 */
export type CallLogStats = CallLogStatsWire

// ---------------------------------------------------------------------------
// 运行总览分析 DTO（`GET /admin/api-logs/analytics`）
// ---------------------------------------------------------------------------

/** 总览 KPI 汇总；`success_rate` 0..1，无请求时为 null。 */
export type CallLogAnalyticsKpi = CallLogKpiWire

/** 按日趋势点。 */
export type CallLogAnalyticsTrendPoint = CallLogTrendPointWire

/** 按模型聚合统计行。 */
export type CallLogAnalyticsModelStat = CallLogModelStatWire

/** 按用户聚合统计行。 */
export type CallLogAnalyticsUserStat = CallLogUserStatWire

/** 失败归因聚合行。 */
export type CallLogAnalyticsFailureStat = CallLogFailureStatWire

/** 运行总览分析回执；空集合为 `[]`，models/users/failures 后端截断 ≤50。 */
export type CallLogAnalytics = Omit<
  CallLogAnalyticsWire,
  'kpi' | 'trend' | 'models' | 'users' | 'failures'
> & {
  kpi: CallLogAnalyticsKpi
  trend: CallLogAnalyticsTrendPoint[]
  models: CallLogAnalyticsModelStat[]
  users: CallLogAnalyticsUserStat[]
  failures: CallLogAnalyticsFailureStat[]
}

/** 调用日志操作枚举（生成物 `CallLogOperation`）。 */
export type CallLogOperation = CallLogOperationWire

/** 调用日志读轴筛选；空值 / 未定义 / 空串省略不下发。 */
export type CallLogQuery = CallLogQueryWire

// ---------------------------------------------------------------------------
// 调用日志媒体恢复写轴 DTO
// ---------------------------------------------------------------------------

/** 恢复决策词表：`restore_charge` 重充后重排（金额必须为正）；`waive` 免款重排（金额必须为 0）。 */
export type CallLogRecoveryDecision = 'restore_charge' | 'waive'

/**
 * 单条媒体恢复请求；actor 由后端管理门禁解析，不进入请求体。
 * `task_id` 由后端从存储日志解析（请求体自带的 task_id 被忽略），前端不必也不应发送，
 * 因此在边界从 wire 收窄掉该字段（wire 别名来自 task 合同，仍带 task_id）。
 */
export type CallLogMediaRecoveryRequestDTO = Omit<CallLogMediaRecoveryRequestWire, 'task_id'>

/** 单条恢复结果投影。 */
export type CallLogMediaRecoveryResultDTO = CallLogMediaRecoveryResultWire

/** 批量恢复条目（按日志 id 寻址；task_id 由后端从日志解析）。 */
export type CallLogMediaRecoveryBatchItemDTO = CallLogMediaRecoveryBatchItemWire

/** 批量恢复请求；单次上限对齐后端 `MaxMediaRecoveryBatchSize`（50）。 */
export type CallLogMediaRecoveryBatchRequestDTO = CallLogMediaRecoveryBatchRequestWire

/** 批量回执稳定错误码（与后端 `api.ReceiptError*` 常量词汇一致；未知码由展示层回退通用失败文案）。 */
export type CallLogReceiptErrorCode =
  | 'invalid_request'
  | 'call_log_not_found'
  | 'call_log_no_task'
  | 'task_recovery_failed'
  | 'recovery_conflict'

/** 批量回执：`result` 与 `error` 恰有其一；`error` 为后端稳定错误码字符串。 */
export type CallLogMediaRecoveryReceiptDTO = CallLogMediaRecoveryReceiptWire

/** 批量恢复部分成功回执；`items` 永不为空。 */
export type CallLogMediaRecoveryBatchResultDTO = CallLogMediaRecoveryBatchResultWire

/** URL 转存恢复请求；actor 由后端管理门禁解析，不进入请求体。 */
export type CallLogUrlRecoveryRequestDTO = CallLogRecoverByURLRequestWire

/** URL 转存恢复结果投影（与媒体恢复回执同形）。 */
export type CallLogUrlRecoveryResultDTO = CallLogMediaRecoveryResultWire

/** query-task 命中的关联媒体资源标识（只读投影）。 */
export type CallLogQueryUpstreamResourceDTO = CallLogQueryUpstreamResourceWire

/** query-task 单条结果投影（旧字段 stage / poll_count / summary 已无事实源，不再下发）。 */
export type CallLogQueryUpstreamResultDTO = CallLogQueryUpstreamResultWire

/** query-task 单条输入；actor 由后端管理门禁解析，不进入请求体。 */
export type CallLogQueryUpstreamInputDTO = CallLogQueryUpstreamRequestWire

/** 批量查询条目（按日志 id 寻址）。 */
export type CallLogQueryUpstreamBatchItemDTO = CallLogQueryTaskBatchItemWire

/** 批量查询请求；单次上限对齐后端批量规模（50）。 */
export type CallLogQueryUpstreamBatchRequestDTO = CallLogQueryTaskBatchRequestWire

/** 批量查询回执：`result` 与 `error` 恰有其一；`error` 为后端稳定错误码字符串。 */
export type CallLogQueryUpstreamReceiptDTO = CallLogQueryTaskBatchReceiptWire

/** 批量查询部分成功回执；`items` 永不为空。 */
export type CallLogQueryUpstreamBatchResultDTO = CallLogQueryTaskBatchResultWire

// ---------------------------------------------------------------------------
// 配置导入导出（凭证无关的可移植信封，单套 snake_case wire）
// ---------------------------------------------------------------------------

/** 后台渠道配置导出信封顶层。 */
export type ChannelTransferFileDTO = ChannelTransferFileWire

/** 导出信封中的单个渠道（不含任何凭证）。 */
export type ChannelTransferChannelDTO = ChannelTransferChannelWire

/** 导出信封中的单个渠道模型。 */
export type ChannelTransferModelDTO = ChannelTransferModelWire

/** 导出信封中的单个定价档。 */
export type ChannelTransferTierDTO = ChannelTransferTierWire

/** 导入回执：逐渠道成败与计数，不以 boolean 含糊表达。 */
export type ChannelTransferResultDTO = ChannelTransferResultWire

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type ChannelAdminErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'route'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface ChannelAdminError {
  kind: ChannelAdminErrorCode
  status: number
  code: string
  message: string
}
