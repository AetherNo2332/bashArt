/**
 * 轴：支付渠道配置与商品。
 *
 * 归属：payment 能力包管理面（渠道目录 / 脱敏配置 / 商品 / 币种汇率）。
 *
 * 归属判定：渠道 manifest、脱敏配置、商品目录与币种汇率是支付侧的配置事实，与订单资金事实分开；写轴统一落 AdminWriteResult。
 *
 * 可用性表达：渠道目录 / 配置 / 商品列表 / 汇率读轴未接通返回 PaymentChannelUnavailable（null），不造假配置或目录。
 *
 * 失败语义：写轴 AdminWriteResult；探测与配置读轴 null = 不可用。
 */

import type {
  AdminListPage,
  AdminPaymentChannelCatalog,
  AdminPaymentChannelConfig,
  AdminPaymentChannelWrite,
  AdminPaymentProductQuery,
  AdminPaymentProbeResult,
  AdminPaymentProduct,
  AdminPaymentSettings,
  AdminPaymentSettingsWrite,
  AdminRow,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 支付渠道配置轴的「未接通」值：null（不是「该渠道不存在」）。 */
export type PaymentChannelUnavailable = null

/** 支付渠道配置与商品轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface PaymentChannelPorts {
  listPaymentChannelCatalog(): Promise<AdminPaymentChannelCatalog[] | PaymentChannelUnavailable>
  listPaymentChannelConfigs(): Promise<AdminPaymentChannelConfig[] | PaymentChannelUnavailable>
  getPaymentChannelConfig(channelId: string): Promise<AdminPaymentChannelConfig | PaymentChannelUnavailable>
  savePaymentChannelConfig(channelId: string, write: AdminPaymentChannelWrite): Promise<AdminWriteResult>
  enablePaymentChannel(channelId: string, enabled: boolean): Promise<AdminWriteResult>
  probePaymentChannel(channelId: string): Promise<AdminPaymentProbeResult | PaymentChannelUnavailable>
  getPaymentSettings(): Promise<AdminPaymentSettings | PaymentChannelUnavailable>
  updatePaymentSettings(write: AdminPaymentSettingsWrite): Promise<AdminWriteResult>
  listPaymentProducts(
    query?: AdminPaymentProductQuery,
  ): Promise<AdminListPage<AdminRow> | PaymentChannelUnavailable>
  createPaymentProduct(product: AdminPaymentProduct): Promise<AdminWriteResult>
  updatePaymentProduct(id: string, product: AdminPaymentProduct): Promise<AdminWriteResult>
  activatePaymentProduct(id: string, active: boolean): Promise<AdminWriteResult>
}
