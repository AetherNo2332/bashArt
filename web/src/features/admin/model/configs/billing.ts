import type { AdminConfig, AdminNavConfig, ConfigField } from '../types'
import { COL_AMOUNT, COL_CHANNEL, COL_CHECKED, COL_CODE, COL_CODE_SUFFIX, COL_DAY, COL_EXPIRES_AT, COL_ID, COL_KIND, COL_MISMATCHED, COL_MODEL, COL_NAME, COL_ORDER, COL_ORDER_CREDITS, COL_PAYMENT_METHODS, COL_PRICE, COL_RATE, COL_RECHARGE_CENTS, COL_REFERRED, COL_REFERRER, COL_STATUS, COL_STOCK, COL_TIME, COL_USER, COL_VERSION } from './columns'

/** C 组第一段（支付 / 额度）：订单、额度操作、兑换码、推广佣金。 */

const PAYMENT_SETTINGS_FIELDS: readonly ConfigField[] = [
  { key: 'defaultCurrency', labelKey: 'admin.field.defaultCurrency', kind: 'text', required: true },
  {
    key: 'usdCnyRateMicros',
    labelKey: 'admin.field.usdCnyRateMicros',
    kind: 'number',
    required: true,
    min: 1,
    hintKey: 'admin.field.usdCnyRateMicros.hint',
  },
]

export const BILLING_CONFIGS: readonly AdminNavConfig[] = [
  // B 组收敛为单入口：渠道 / 全部模型 / 逻辑模型三视图与服务商目录、默认模型、
  // 模型来源弹窗均由 ChannelsWorkspace 承载；后端能力包、端口与 HTTP 端点不变。
  // ── C 支付 / 额度 ─────────────────────────────────────────────────────────
  {
    id: 'payments',
    group: 'C',
    route: '/admin/payments',
    titleKey: 'admin.config.payments.title',
    descriptionKey: 'admin.config.payments.description',
    kind: 'list',
    // 订单读轴、三条导出与查单 / 关单 / 退款写面均已接通 payment 能力包，不再声明缺口。
    port: 'listPayments',
    columns: [COL_ORDER, COL_USER, COL_AMOUNT, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.logs.filter.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
    ],
    rowActions: [
      { key: 'queryOrder', labelKey: 'admin.action.queryOrder', variant: 'outline', intent: 'queryPaymentOrder' },
      { key: 'closeOrder', labelKey: 'admin.action.closeOrder', variant: 'danger', intent: 'closePaymentOrder' },
      {
        key: 'refundOrder',
        labelKey: 'admin.action.refund',
        variant: 'danger',
        intent: 'refundPaymentOrder',
        // 仅可退款状态展示退款：已支付可发起、退款中可重试、已退款幂等回放；pending/closed/failed 不可退款。
        showWhenStatus: ['paid', 'refunding', 'refunded'],
      },
    ],
    actions: [
      {
        key: 'exportOrders',
        labelKey: 'admin.action.exportOrders',
        variant: 'outline',
        intent: 'exportPaymentOrders',
      },
    ],
  },
  {
    id: 'credit-operations',
    group: 'C',
    route: '/admin/credit-operations',
    titleKey: 'admin.config.credit-operations.title',
    descriptionKey: 'admin.config.credit-operations.description',
    kind: 'list',
    // 订单读轴：行内结算 / 退款作用于账单订单；跨用户流水读轴 listCreditOperations 仍保留。
    port: 'listBillingOrders',
    columns: [COL_ORDER, COL_USER, COL_KIND, COL_MODEL, COL_AMOUNT, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'settle', labelKey: 'admin.action.settle', variant: 'outline', intent: 'resolveBillingOrder' },
      { key: 'refund', labelKey: 'admin.action.refund', variant: 'danger', intent: 'resolveBillingOrder' },
    ],
    actions: [
      { key: 'bulkResolve', labelKey: 'admin.action.bulkResolve', variant: 'outline', intent: 'resolveBillingOrdersBatch' },
      { key: 'grant', labelKey: 'admin.action.adjustCredit', variant: 'default', intent: 'grantCredits' },
    ],
  },
  {
    id: 'redemption-codes',
    group: 'C',
    route: '/admin/redemption-codes',
    titleKey: 'admin.config.redemption-codes.title',
    descriptionKey: 'admin.config.redemption-codes.description',
    kind: 'list',
    port: 'listRedemptionCodes',
    columns: [COL_CODE, COL_AMOUNT, COL_STATUS, COL_EXPIRES_AT, COL_TIME],
    actions: [
      { key: 'batch', labelKey: 'admin.action.newBatch', variant: 'default', intent: 'createRedeemBatch' },
    ],
    rowActions: [
      { key: 'disable', labelKey: 'admin.action.disable', variant: 'danger', intent: 'disableRedemptionBatch' },
    ],
    detail: {
      port: 'listRedeemCodes',
      titleKey: 'admin.redeem.detail.title',
      rowIdKey: 'code',
      columns: [
        COL_CODE_SUFFIX,
        COL_AMOUNT,
        COL_STATUS,
        { key: 'redeemedBy', labelKey: 'admin.column.redeemedBy' },
        COL_EXPIRES_AT,
        COL_TIME,
      ],
    },
  },
  {
    id: 'referral',
    group: 'C',
    route: '/admin/referral',
    titleKey: 'admin.config.referral.title',
    descriptionKey: 'admin.config.referral.description',
    kind: 'list',
    port: 'listAffiliateCommissions',
    columns: [COL_REFERRER, COL_REFERRED, COL_ORDER_CREDITS, COL_RATE, COL_AMOUNT, COL_RECHARGE_CENTS, COL_TIME],
  },
]

export const BILLING_EMBEDDED_CONFIGS: readonly AdminConfig[] = [
  {
    id: 'payment-reconciliations',
    group: 'C',
    titleKey: 'admin.config.payment-reconciliations.title',
    descriptionKey: 'admin.config.payment-reconciliations.description',
    kind: 'list',
    // 批次读轴 / 明细抽屉 / 导出与手动对账写面均已接通，不再声明缺口。
    port: 'listPaymentReconciliations',
    columns: [COL_DAY, COL_CHECKED, COL_MISMATCHED, COL_STATUS, COL_TIME],
    actions: [
      {
        key: 'runReconciliation',
        labelKey: 'admin.action.runReconciliation',
        variant: 'default',
        intent: 'runPaymentReconciliation',
      },
      {
        key: 'exportRuns',
        labelKey: 'admin.action.exportRuns',
        variant: 'outline',
        intent: 'exportPaymentRuns',
      },
    ],
    detail: {
      port: 'listPaymentReconciliationItems',
      titleKey: 'admin.reconciliation.detail.title',
      rowIdKey: 'id',
      columns: [
        COL_ORDER,
        COL_KIND,
        COL_ID,
        COL_TIME,
        { key: 'memo', labelKey: 'admin.column.memo' },
      ],
    },
  },
  {
    id: 'payment-channels',
    group: 'C',
    titleKey: 'admin.config.payment-channels.title',
    descriptionKey: 'admin.config.payment-channels.description',
    kind: 'list',
    // 渠道目录（字段声明 / 支付方式 / 能力 / 过期策略）与脱敏配置全由后端 manifest 派生。
    port: 'listPaymentChannelConfigs',
    columns: [COL_CHANNEL, COL_STATUS, COL_PAYMENT_METHODS, COL_VERSION, COL_TIME],
    actions: [
      {
        key: 'refreshCatalog',
        labelKey: 'admin.action.refreshPaymentChannelCatalog',
        variant: 'ghost',
        intent: 'refreshPaymentChannelCatalog',
      },
    ],
    rowActions: [
      {
        key: 'configure',
        labelKey: 'admin.action.configurePaymentChannel',
        variant: 'outline',
        intent: 'editPaymentChannelConfig',
      },
      {
        key: 'enable',
        labelKey: 'admin.action.enable',
        variant: 'outline',
        intent: 'enablePaymentChannel',
      },
      {
        key: 'probe',
        labelKey: 'admin.action.probe',
        variant: 'ghost',
        intent: 'probePaymentChannel',
      },
    ],
  },
  {
    id: 'payment-products',
    group: 'C',
    titleKey: 'admin.config.payment-products.title',
    descriptionKey: 'admin.config.payment-products.description',
    kind: 'list',
    // 商品目录读面已接通（GET /payment/admin/products，分页 + active / keyword 筛选）；
    // 后端 Product 无 CreatedAt / UpdatedAt，故不声明时间列，改列价格 / 库存 / 上下架状态。
    // 写面（新建 / 更新 / 启停）按后端既有路由保持可用。
    port: 'listPaymentProducts',
    columns: [COL_NAME, COL_KIND, COL_PRICE, COL_STOCK, COL_STATUS],
    actions: [
      {
        key: 'new',
        labelKey: 'admin.action.createPaymentProduct',
        variant: 'default',
        intent: 'createPaymentProduct',
      },
    ],
    rowActions: [
      {
        key: 'edit',
        labelKey: 'admin.common.edit',
        variant: 'outline',
        intent: 'updatePaymentProduct',
      },
      {
        key: 'activate',
        labelKey: 'admin.action.activate',
        variant: 'outline',
        intent: 'activatePaymentProduct',
      },
    ],
  },
  {
    id: 'payment-settings',
    group: 'C',
    titleKey: 'admin.config.payment-settings.title',
    descriptionKey: 'admin.config.payment-settings.description',
    kind: 'form',
    port: 'getPaymentSettings',
    fields: PAYMENT_SETTINGS_FIELDS,
    actions: [
      {
        key: 'save',
        labelKey: 'admin.action.updatePaymentSettings',
        variant: 'default',
        intent: 'updatePaymentSettings',
      },
    ],
  },
]
