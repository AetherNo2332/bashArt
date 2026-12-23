/**
 * 轴：电商配置。
 *
 * 归属：ecommerce 业务域（Agent 配置、知识库、技能与分类目录）。
 *
 * 归属判定：电商域的四份配置事实同属一个业务域配置面，只读无写；按子目录拆会多出四个没有独立不变量的壳。
 *
 * 可用性表达：Agent 配置读轴未接通返回 EcommerceUnavailable（null）；其余列表读轴失败抛错。
 *
 * 失败语义：读轴 null = 不可用；列表读轴失败抛错。
 */

import type {
  AdminListPage,
  AdminRow,
} from '../types'

/** 电商配置轴的「未接通」值：null（不是「没有配置」）。 */
export type EcommerceUnavailable = null

/** 电商配置轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface EcommercePorts {
  getEcommerceAgentConfig(): Promise<AdminRow | EcommerceUnavailable>
  listEcommerceKnowledge(): Promise<AdminListPage<AdminRow>>
  listEcommerceSkills(): Promise<AdminListPage<AdminRow>>
  listEcommerceCategories(): Promise<AdminListPage<AdminRow>>
}
