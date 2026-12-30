/**
 * 轴：系统渠道与渠道模型。
 *
 * 归属：channeladmin 能力包（渠道 / 渠道模型配置、排序、启停、导入导出）。
 *
 * 归属判定：渠道与渠道模型是一份 provider 目录事实（渠道持凭证与顺序，渠道模型挂在渠道下），写规则同源；健康探测是读时聚合，另立一轴。
 *
 * 可用性表达：配置读轴（listChannels / listModels）失败抛错；导出轴未接通返回 ProviderUnavailable（null），不伪造文件。
 *
 * 失败语义：写轴返回分类化回执 AdminWriteResult；导入轴返回逐渠道成败明细 ChannelConfigImportResult；导出轴 null = 不可用。
 */

import type {
  AdminListPage,
  AdminRow,
  ChannelConfigImportResult,
  ChannelModelWriteInput,
  ChannelWriteInput,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 系统渠道轴的「未接通」值：null（导出轴不伪造下载文件）。 */
export type ProviderUnavailable = null

/** 系统渠道与渠道模型轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface ProviderPorts {
  listChannels(): Promise<AdminListPage<AdminRow>>
  listModels(): Promise<AdminListPage<AdminRow>>
  createChannel(input: ChannelWriteInput): Promise<AdminWriteResult>
  updateChannel(id: string, input: ChannelWriteInput): Promise<AdminWriteResult>
  deleteChannel(id: string): Promise<AdminWriteResult>
  createChannelModel(input: ChannelModelWriteInput): Promise<AdminWriteResult>
  updateChannelModel(id: string, input: ChannelModelWriteInput): Promise<AdminWriteResult>
  deleteChannelModel(id: string): Promise<AdminWriteResult>
  toggleChannelModel(id: string, enabled: boolean): Promise<AdminWriteResult>
  reorderChannels(ids: string[]): Promise<AdminWriteResult>
  reorderChannelModels(channelId: string, ids: string[]): Promise<AdminWriteResult>
  /** 导出凭证无关 JSON 信封；ids 为空导出全部，传入单 id 导出单渠道。 */
  exportChannelsConfig(ids?: string[]): Promise<Blob | ProviderUnavailable>
  importChannelsConfig(file: File): Promise<ChannelConfigImportResult>
  /** 复制渠道（含模型与价格档，不含凭证）。 */
  duplicateChannel(id: string): Promise<AdminWriteResult>
  /** 单独更新渠道并发上限。 */
  updateConcurrencyLimit(id: string, limit: number): Promise<AdminWriteResult>
  /** 启停一个渠道。 */
  toggleChannel(id: string, enabled: boolean): Promise<AdminWriteResult>
  /** 按渠道读取其模型列表（含停用模型）。 */
  listChannelModelsByChannel(channelId: string): Promise<AdminRow[]>
}
