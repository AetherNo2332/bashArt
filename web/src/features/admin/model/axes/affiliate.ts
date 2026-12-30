/**
 * 轴：推广与返佣。
 *
 * 归属：affiliate 能力包（推广人 / 返佣策略 / 佣金流水 / 注册·签到赠送策略）。
 *
 * 归属判定：推广人画像、返佣策略、佣金流水与赠送策略同属 affiliate 的一份资格规则与账；拆开就会出现第二个「谁是推广人 / 赠送怎么发」的判定者。
 *
 * 可用性表达：推广人 / 策略读轴未接通返回 AffiliateUnavailable（null），不伪造推广数据或策略快照；佣金列表读轴失败抛错。
 *
 * 失败语义：读轴 null = 不可用；列表读轴失败抛错；赠送策略写轴返回分类化 AdminWriteResult。
 */

import type {
  AdminAffiliateBonusPolicy,
  AdminAffiliateBonusPolicySnapshot,
  AdminAffiliateCommissionQuery,
  AdminListPage,
  AdminPromoterView,
  AdminRow,
  AffiliateSettingsView,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 推广返佣轴的「未接通」值：null（不是「该用户不是推广人」）。 */
export type AffiliateUnavailable = null

/** 推广与返佣轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AffiliatePorts {
  getAdminPromoter(userId: string): Promise<AdminPromoterView | AffiliateUnavailable>
  getAffiliateSettings(): Promise<AffiliateSettingsView | AffiliateUnavailable>
  listAffiliateCommissions(query?: AdminAffiliateCommissionQuery): Promise<AdminListPage<AdminRow>>
  /** 赠送策略读轴：未接通 / 403 诚实返回 null，不当作默认策略。 */
  getAffiliateBonusPolicy(): Promise<AdminAffiliateBonusPolicySnapshot | AffiliateUnavailable>
  /** 赠送策略写轴：CAS 保存，冲突以 kind='conflict' 表达。 */
  saveAffiliateBonusPolicy(
    policy: AdminAffiliateBonusPolicy,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  /** 赠送策略恢复默认：CAS 复位内置默认，冲突以 kind='conflict' 表达。 */
  resetAffiliateBonusPolicy(expectedRevision: number): Promise<AdminWriteResult>
}
