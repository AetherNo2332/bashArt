/**
 * affiliate 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  AffiliateAdminPromoterWire,
  AffiliateBindRequest,
  AffiliateBindResult,
  AffiliateBonusPolicySaveRequest,
  AffiliateBonusPolicySnapshotWire,
  AffiliateBonusStatus,
  AffiliateCheckinGrant,
  AffiliateCommissionPage,
  AffiliateCommissionQuery,
  AffiliateEligibilityView,
  AffiliateReferralInviteePage,
  AffiliateReferralInviteeQuery,
  AffiliateReferralOverview,
  AffiliateSettings,
} from './contracts'

/** 绑定轴：登录调用者按推广码绑定到推广者（referred user 永远是会话本人）。 */
export interface AffiliateBindPort {
  bind(req: AffiliateBindRequest, signal?: AbortSignal): Promise<AffiliateBindResult>
}

/** 策略读取轴：读取 policysettings 中的 affiliate 开关 / 模式 / 默认比例。 */
export interface AffiliateSettingsPort {
  settings(signal?: AbortSignal): Promise<AffiliateSettings>
}

/** 后台佣金读轴：管理员分页查看佣金记录（非管理员 403）。 */
export interface AffiliateAdminPort {
  commissions(query?: AffiliateCommissionQuery, signal?: AbortSignal): Promise<AffiliateCommissionPage>
}

/**
 * 管理端推广者读轴：按 user_id 读取单个推广者的推广码 / 策略快照 / 聚合统计
 * （独立于佣金分页轴，非管理员 403）。
 */
export interface AffiliateAdminPromoterPort {
  adminPromoter(userId: string, signal?: AbortSignal): Promise<AffiliateAdminPromoterWire>
}

/**
 * 管理端赠送策略轴：读取注册 / 签到赠送策略快照；CAS 保存与复位（非管理员 403，
 * 修订号冲突以后端分类化错误表达，前端不二次比较版本）。
 */
export interface AffiliateAdminPolicyPort {
  getBonusPolicy(signal?: AbortSignal): Promise<AffiliateBonusPolicySnapshotWire>
  saveBonusPolicy(
    req: AffiliateBonusPolicySaveRequest,
    signal?: AbortSignal,
  ): Promise<AffiliateBonusPolicySnapshotWire>
  resetBonusPolicy(expectedRevision: number, signal?: AbortSignal): Promise<AffiliateBonusPolicySnapshotWire>
}

/**
 * 用户侧推广读轴：本人推广概览、被邀请人列表、本人返佣记录。调用者身份由后端
 * 会话解析，前端不传 user_id 字段。
 */
export interface AffiliateOverviewReaderPort {
  overview(signal?: AbortSignal): Promise<AffiliateReferralOverview>
  invitees(
    query?: AffiliateReferralInviteeQuery,
    signal?: AbortSignal,
  ): Promise<AffiliateReferralInviteePage>
  ownCommissions(
    query?: AffiliateCommissionQuery,
    signal?: AbortSignal,
  ): Promise<AffiliateCommissionPage>
}

/** 奖励 / 签到轴：注册赠送与签到状态读取、每日签到动作（同日幂等）。 */
export interface AffiliateBonusPort {
  bonusStatus(signal?: AbortSignal): Promise<AffiliateBonusStatus>
  checkin(signal?: AbortSignal): Promise<AffiliateCheckinGrant>
}

/** 资格判定轴：共享谓词后端求值，前端只透传 verdict，不二次判断资格。 */
export interface AffiliateEligibilityPort {
  eligibility(signal?: AbortSignal): Promise<AffiliateEligibilityView>
}