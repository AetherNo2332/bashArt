/**
 * 轴：推广与返佣。
 *
 * 归属：affiliate 能力包（推广人 / 返佣策略 / 佣金流水）。
 *
 * 归属判定：推广人画像、返佣策略与佣金流水同属 affiliate 的一份资格规则与账；拆开就会出现第二个「谁是推广人」的判定者。
 *
 * 可用性表达：推广人 / 策略读轴未接通返回 AffiliateUnavailable（null），不伪造推广数据或策略快照；佣金列表读轴失败抛错。
 *
 * 失败语义：读轴 null = 不可用；列表读轴失败抛错。
 */

import type {
  AdminListPage,
  AdminPromoterView,
  AdminRow,
  AffiliateSettingsView,
} from '../types'

/** 推广返佣轴的「未接通」值：null（不是「该用户不是推广人」）。 */
export type AffiliateUnavailable = null

/** 推广与返佣轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AffiliatePorts {
  getAdminPromoter(userId: string): Promise<AdminPromoterView | AffiliateUnavailable>
  getAffiliateSettings(): Promise<AffiliateSettingsView | AffiliateUnavailable>
  listAffiliateCommissions(): Promise<AdminListPage<AdminRow>>
}
