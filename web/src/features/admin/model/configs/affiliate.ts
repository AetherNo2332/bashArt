import type { AdminConfig, AdminNavConfig, ConfigField } from '../types'

/** C 组第二段：赠送策略面板（路由挂在 /admin/settings 下，故在注册表中位于设置中心之后）。 */

/**
 * 推广返佣设置，对齐 affiliate 注册在 policysettings 的三个键：
 * `affiliate.enabled`（bool）、`affiliate.mode`（all | assigned）、`affiliate.rate_bps`（0–5000）。
 * 适配器逐键 CAS 搬运；模式与上限校验由后端 KeySpec 裁决。
 */
const REFERRAL_SETTINGS_FIELDS: readonly ConfigField[] = [
  {
    key: 'affiliateEnabled',
    labelKey: 'admin.field.affiliateEnabled',
    kind: 'switch',
    hintKey: 'admin.field.affiliateEnabled.hint',
  },
  {
    key: 'affiliateMode',
    labelKey: 'admin.field.affiliateMode',
    kind: 'select',
    options: [
      { value: 'all', labelKey: 'admin.field.affiliateMode.all' },
      { value: 'assigned', labelKey: 'admin.field.affiliateMode.assigned' },
    ],
  },
  {
    key: 'affiliateRateBps',
    labelKey: 'admin.field.affiliateRateBps',
    kind: 'number',
    min: 0,
    max: 5000,
    hintKey: 'admin.field.affiliateRateBps.hint',
  },
]

export const AFFILIATE_POLICY_CONFIGS: readonly AdminNavConfig[] = [
  {
    id: 'affiliate-policy',
    group: 'C',
    route: '/admin/settings/affiliate-policy',
    titleKey: 'admin.config.affiliate-policy.title',
    descriptionKey: 'admin.config.affiliate-policy.description',
    // 赠送策略（affiliate 能力包）：注册 / 签到赠送额度编辑、CAS 保存与恢复默认，独立面板承载；
    // 策略键与校验由能力包合同自持，注册表只声明页面形态与取数端口。
    kind: 'affiliate-policy',
    port: 'getAffiliateBonusPolicy',
  },
]

export const AFFILIATE_EMBEDDED_CONFIGS: readonly AdminConfig[] = [
  {
    id: 'referral-settings',
    group: 'F',
    titleKey: 'admin.config.referral-settings.title',
    descriptionKey: 'admin.config.referral-settings.description',
    kind: 'form',
    // 多键投影（affiliate.enabled / affiliate.mode / affiliate.rate_bps）；scope 由适配器按 id 分派。
    port: 'getPolicySetting',
    fields: REFERRAL_SETTINGS_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
]
