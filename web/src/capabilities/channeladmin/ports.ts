import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
} from './contracts'

/**
 * channeladmin 后台读轴端口（注入端口，不直连 services）。
 *
 * 本轮接通只读：渠道列表 / 跨渠道模型聚合 / 健康汇总。
 * 上游拉取、导入、连接探测、批量启停、排序写路径尚未经此端口接通，
 * 保持未接，不在前端造假提交链路。
 */
export interface ChannelAdminPort {
  /** 列出后台系统渠道（含禁用渠道）。 */
  listChannels(): Promise<AdminChannelDTO[]>
  /** 列出跨渠道模型聚合（含禁用渠道与模型）。 */
  listChannelModels(): Promise<AdminChannelModelDTO[]>
  /** 读取渠道健康汇总（读时聚合）。 */
  listChannelHealth(): Promise<AdminChannelHealthDTO[]>
}
