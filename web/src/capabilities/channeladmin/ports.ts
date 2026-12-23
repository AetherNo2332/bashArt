import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  CallLogAnalytics,
  CallLogPage,
  CallLogQuery,
  CallLogRecord,
  CallLogStats,
  ChannelModelWriteDTO,
  ChannelWriteDTO,
  ChannelTransferFileDTO,
  ChannelTransferResultDTO,
  ProbeResultDTO,
  UpstreamCandidateDTO,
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
