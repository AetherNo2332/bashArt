/**
 * 轴：渠道健康与上游候选。
 *
 * 归属：channeladmin 能力包的读时聚合与上游探测。
 *
 * 归属判定：健康度是读时聚合（不轮询、不落表），上游候选与连通性探测是一次性探测事实；两者都不写渠道配置，与配置轴的写规则不同。
 *
 * 可用性表达：健康 / 探测读轴未接通或失败返回 ProviderProbeUnavailable（null），不造假健康数据或候选行。
 *
 * 失败语义：读轴 null = 不可用；导入上游候选写轴返回 AdminWriteResult。
 */

import type {
  AdminChannelHealth,
  AdminChannelModelHealth,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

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

/** 渠道探测轴的「未接通 / 探测失败」值：null。 */
export type ProviderProbeUnavailable = null

/** 渠道健康与上游候选轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface ProviderProbePorts {
  listChannelHealth(): Promise<AdminChannelHealth[] | ProviderProbeUnavailable>
  listChannelModelHealth(channelId?: string): Promise<AdminChannelModelHealth[] | ProviderProbeUnavailable>
  fetchUpstreamModels(channelId: string): Promise<UpstreamCandidateRow[] | ProviderProbeUnavailable>
  probeChannelModel(id: string): Promise<ProbeRow | ProviderProbeUnavailable>
  importUpstreamModels(channelId: string, candidates: UpstreamCandidateRow[]): Promise<AdminWriteResult>
}
