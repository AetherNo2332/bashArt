import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  AdminPriceTierDTO,
  CallLogAnalytics,
  CallLogMediaRecoveryBatchRequestDTO,
  CallLogMediaRecoveryBatchResultDTO,
  CallLogMediaRecoveryRequestDTO,
  CallLogMediaRecoveryResultDTO,
  CallLogPage,
  CallLogQuery,
  CallLogRecord,
  CallLogStats,
  ChannelModelBatchResultDTO,
  ChannelModelPricePatchDTO,
  ChannelModelWriteDTO,
  ChannelWriteDTO,
  ChannelTransferFileDTO,
  ChannelTransferResultDTO,
  ProbeResultDTO,
  UpstreamCandidateDTO,
  CallLogQueryUpstreamBatchRequestDTO,
  CallLogQueryUpstreamBatchResultDTO,
  CallLogQueryUpstreamInputDTO,
  CallLogQueryUpstreamResultDTO,
  CallLogUrlRecoveryRequestDTO,
  CallLogUrlRecoveryResultDTO,
} from './contracts'

/**
 * channeladmin 后台端口（注入端口，不直连 services）。
 *
 * 读轴：渠道列表 / 跨渠道模型聚合 / 健康汇总 / 调用日志读面。
 * 写轴：模型启停、渠道与渠道模型排序、上游拉取 / 导入、连接探测。
 * 端口失败抛分类化 `ChannelAdminError`；不返回 boolean / null 含糊成功。
 */
export interface ChannelAdminPort {
  /** 列出后台系统渠道（含禁用渠道）。 */
  listChannels(): Promise<AdminChannelDTO[]>
  /** 列出跨渠道模型聚合（含禁用渠道与模型）。 */
  listChannelModels(): Promise<AdminChannelModelDTO[]>
  /** 读取渠道健康汇总（读时聚合）。 */
  listChannelHealth(): Promise<AdminChannelHealthDTO[]>
  /** 读取模型级健康快照（读时聚合）；channelId 有值时按渠道过滤。 */
  listChannelModelHealth(channelId?: string): Promise<AdminChannelModelHealthDTO[]>

  /** 启停一个渠道模型。 */
  toggleChannelModel(id: string, enabled: boolean): Promise<AdminChannelModelDTO>
  /** 按给定 id 顺序重排全部系统渠道。 */
  reorderChannels(ids: string[]): Promise<void>
  /** 按给定 id 顺序重排某渠道的全部模型。 */
  reorderChannelModels(channelId: string, ids: string[]): Promise<void>
  /** 拉取上游模型候选。 */
  fetchUpstreamModels(channelId: string): Promise<UpstreamCandidateDTO[]>
  /** 导入所选上游候选为渠道模型。 */
  importUpstreamModels(
    channelId: string,
    candidates: UpstreamCandidateDTO[],
  ): Promise<AdminChannelModelDTO[]>
  /** 探测一个渠道模型的上游连通性。 */
  probeChannelModel(id: string): Promise<ProbeResultDTO>

  /** 创建一个系统渠道，返回带真实 revision 的展示实体。 */
  createChannel(input: ChannelWriteDTO): Promise<AdminChannelDTO>
  /** 更新一个系统渠道；密钥留空保留旧值。返回带真实 revision 的实体。 */
  updateChannel(id: string, input: ChannelWriteDTO): Promise<AdminChannelDTO>
  /** 删除一个系统渠道（软删除）。 */
  deleteChannel(id: string): Promise<void>
  /** 创建或 upsert 一个渠道模型，返回带真实 revision 的实体。 */
  createChannelModel(input: ChannelModelWriteDTO): Promise<AdminChannelModelDTO>
  /** 更新一个渠道模型，返回带真实 revision 的实体。 */
  updateChannelModel(id: string, input: ChannelModelWriteDTO): Promise<AdminChannelModelDTO>
  /** 删除一个渠道模型（软删除）。 */
  deleteChannelModel(id: string): Promise<void>
  /** 导出系统渠道配置为凭证无关的可移植信封；ids 为空导出全部。 */
  exportChannels(ids?: string[]): Promise<ChannelTransferFileDTO>
  /** 导入配置文件信封；format 门禁由后端 fail-closed。 */
  importChannels(file: ChannelTransferFileDTO): Promise<ChannelTransferResultDTO>
}

/**
 * 渠道工作区扩展轴（渠道复制 / 并发 / 按渠道模型 / 规格价格档 / 批量写）。
 * 与基础 `ChannelAdminPort` 分开声明，方便装配层按方法存在性逐条探测。
 */
export interface ChannelAdminWorkspacePort {
  /** 复制一个渠道（配置、模型与价格档；不复制凭证）。 */
  duplicateChannel(id: string): Promise<AdminChannelDTO>
  /** 单独更新渠道并发上限。 */
  updateConcurrencyLimit(id: string, limit: number): Promise<AdminChannelDTO>
  /** 读取单个渠道下的全部模型记录。 */
  listChannelModelsByChannel(channelId: string): Promise<AdminChannelModelDTO[]>
  /** 读取一个渠道模型的全部规格价格档。 */
  listPriceTiers(channelModelId: string): Promise<AdminPriceTierDTO[]>
  /** 创建或更新一个规格价格档。 */
  savePriceTier(tier: AdminPriceTierDTO): Promise<AdminPriceTierDTO>
  /** 删除一个规格价格档。 */
  deletePriceTier(id: string): Promise<void>
  /** 批量软删除渠道模型。 */
  batchDeleteChannelModels(ids: string[]): Promise<ChannelModelBatchResultDTO>
  /** 批量更新所选模型的指定价格列。 */
  batchRepriceChannelModels(
    ids: string[],
    patch: ChannelModelPricePatchDTO,
  ): Promise<ChannelModelBatchResultDTO>
  /** 批量更新所选模型的请求协议。 */
  batchUpdateChannelModelProtocol(
    ids: string[],
    protocol: string,
  ): Promise<ChannelModelBatchResultDTO>
}

/** 调用日志管理员读轴：分页列表、详情、聚合统计、媒体与 CSV 导出（非管理员 403）。 */
export interface CallLogAdminReadPort {
  listLogs(query?: CallLogQuery, signal?: AbortSignal): Promise<CallLogPage>
  logDetail(id: string, signal?: AbortSignal): Promise<CallLogRecord>
  logStats(query?: CallLogQuery, signal?: AbortSignal): Promise<CallLogStats>
  /** 读取日志关联媒体原始字节；无媒体 / 非 2xx 抛分类化 `ChannelAdminError`。 */
  logMedia(id: string, signal?: AbortSignal): Promise<Blob>
  /** 运行总览分析聚合；query 复用日志筛选，缺省最近 30 天。 */
  logAnalytics(query?: CallLogQuery, signal?: AbortSignal): Promise<CallLogAnalytics>
  exportLogsCsv(query?: CallLogQuery, signal?: AbortSignal): Promise<Blob>
}

/**
 * 调用日志媒体恢复写轴：单条 / 批量恢复与上游任务查询。
 * 后端恢复 / 查询链路未接通时 fail-closed（503）；端口失败抛分类化 `ChannelAdminError`。
 */
export interface CallLogAdminRecoveryPort {
  /** 单条媒体恢复：决策 / 金额 / 原因 / 幂等键由前端表单组装。 */
  recoverMedia(
    logId: string,
    body: CallLogMediaRecoveryRequestDTO,
    signal?: AbortSignal,
  ): Promise<CallLogMediaRecoveryResultDTO>
  /** 批量恢复：逐条回执；部分成功不中止其余条目。 */
  recoverMediaBatch(
    body: CallLogMediaRecoveryBatchRequestDTO,
    signal?: AbortSignal,
  ): Promise<CallLogMediaRecoveryBatchResultDTO>
  /** URL 转存恢复：按上游 URL 重新转存媒体；决策 / 金额 / 原因 / 幂等键由前端表单组装。 */
  recoverUrl(
    logId: string,
    body: CallLogUrlRecoveryRequestDTO,
    signal?: AbortSignal,
  ): Promise<CallLogUrlRecoveryResultDTO>
  /** 查询上游任务快照；可选退款决策字段；链路未接通时后端 fail-closed。 */
  queryUpstreamTask(
    logId: string,
    input?: CallLogQueryUpstreamInputDTO,
    signal?: AbortSignal,
  ): Promise<CallLogQueryUpstreamResultDTO>
  /** 批量查询上游任务：逐条回执；部分成功不中止其余条目。 */
  queryUpstreamTaskBatch(
    body: CallLogQueryUpstreamBatchRequestDTO,
    signal?: AbortSignal,
  ): Promise<CallLogQueryUpstreamBatchResultDTO>
}
