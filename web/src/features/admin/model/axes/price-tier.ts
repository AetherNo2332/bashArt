/**
 * 轴：渠道模型规格价格档。
 *
 * 归属：channeladmin 能力包的 `GET /admin/price-tiers`、`POST /admin/price-tiers`、
 * `DELETE /admin/price-tiers/{id}`。
 *
 * 归属判定：规格档是渠道模型 pricing 的声明式覆盖表，读写语义与渠道配置 / 健康聚合不同；
 * 成本价 / 售价 / 加价摘要由 UI 消费本轴真实行，不在前端推算假成本。
 *
 * 失败语义：读轴失败抛错；写轴返回分类化 AdminActionResult，不返回 boolean。
 */

import type { AdminActionResult } from './shared'
import type { AdminPriceTierRecord } from '../types'

/** 规格价格档轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface PriceTierPorts {
  /** 读取某渠道模型的全部规格价格档（含停用档）。 */
  listPriceTiers(channelModelId: string): Promise<AdminPriceTierRecord[]>
  /** 创建或更新一个规格价格档。 */
  savePriceTier(tier: AdminPriceTierRecord): Promise<AdminActionResult>
  /** 删除一个规格价格档。 */
  deletePriceTier(id: string): Promise<AdminActionResult>
}
