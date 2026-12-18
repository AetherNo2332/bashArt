/**
 * affiliate 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  AffiliateBindRequest,
  AffiliateBindResult,
  AffiliateCommissionPage,
  AffiliateCommissionQuery,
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