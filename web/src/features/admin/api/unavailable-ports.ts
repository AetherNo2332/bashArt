import type {
  AdminActionResult,
  AdminDeleteSummary,
  AdminPorts,
  AdminWriteResult,
} from '../model/ports'
import type {
  AdminActivityMetrics,
  AdminFailure,
  AdminFeedbackHandleResult,
  AdminListPage,
  AdminOrderMetrics,
  AdminPaymentOrderResult,
  AdminPaymentReconcileResult,
  AdminPerformanceSnapshotResult,
  AdminProviderCatalogFailure,
  AdminPlatformStorageConfig,
  AdminPlatformStorageProbe,
  AdminRow,
  AdminStorageJobRow,
  AdminStorageProbe,
  AdminStorageResourceStats,
  AdminBatchResult,
  AnalyticsLogStats,
  BillingBulkResolveResult,
  CallLogUpstreamTaskOutcome,
  ChannelConfigImportResult,
  RedeemBatchCreateResult,
} from '../model/types'

/**
 * 未接入回退端口：后端合同未对齐的能力一律返回明确的空 / 不可用结果。
 *
 * 页面据此渲染外壳、表单骨架与空态；这里不造本地假数据、不写假成功回执。
 * 真实 wire 适配由 app 装配层注入实现了 `AdminPorts` 的适配器替换本回退。
 * 回退是无状态单例：引用稳定，避免消费方 effect 因依赖引用变化反复重跑。
 */

const EMPTY_PAGE: AdminListPage<AdminRow> = { rows: [], total: 0, page: 1 }

const EMPTY_JOB_PAGE: AdminListPage<AdminStorageJobRow> = { rows: [], total: 0, page: 1 }

const EMPTY_DELETE_SUMMARY: AdminDeleteSummary = {
  deleted: [],
  failed: [],
  referenced: [],
  references: [],
  referenceTotal: 0,
}

/** 未接入写路径：明确分类为 unavailable，不造假成功回执。 */
const UNAVAILABLE_WRITE: AdminWriteResult = { ok: false, kind: 'unavailable', message: '' }

/** 未接通动作结果：明确分类为 unavailable，不造假成功回执。 */
const UNAVAILABLE_ACTION: AdminActionResult = { ok: false, kind: 'unavailable', message: '' }

/** 未接通技能写操作：明确分类为 unavailable。 */
const UNAVAILABLE_MUTATION: { ok: false } & AdminFailure = {
  ok: false,
  kind: 'unavailable',
  message: '',
}

/** 未接通批量写结果：不伪造受影响行数。 */
const UNAVAILABLE_BATCH: AdminBatchResult = { ok: false, kind: 'unavailable', message: '' }

/** 系统性能完整快照未接通：分类化失败（code 为空），不返回零值快照冒充健康。 */
const UNAVAILABLE_PERFORMANCE: AdminPerformanceSnapshotResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
  code: '',
}

/** 反馈处置未接通：失败回执，不伪造更新后的行。 */
const UNAVAILABLE_FEEDBACK_HANDLE: AdminFeedbackHandleResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
}

/** 导出类端口的未接通失败：以分类化对象抛出，不返回 null 假 Blob。 */
const UNAVAILABLE_FAILURE: AdminFailure = {
  kind: 'unavailable',
  message: '',
  status: 0,
  code: '',
}

/** payment 写轴未接通回执：明确 unavailable，不伪造对账 / 订单结果。 */
const UNAVAILABLE_RECONCILE: AdminPaymentReconcileResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
  status: 0,
  code: '',
}

const UNAVAILABLE_ORDER: AdminPaymentOrderResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
  status: 0,
  code: '',
}

/** 服务商目录向导未接通：分类化 unavailable，不返回空目录 / 假校验通过 / 假安装回执。 */
const UNAVAILABLE_PROVIDER_CATALOG: AdminProviderCatalogFailure = {
  kind: 'unavailable',
  message: '',
  status: 0,
  code: '',
}

const EMPTY_BULK_DISABLE = { disabled: [], skipped: [] }

/** 未接通新建批次：失败回执，不伪造成功与明文码。 */
const UNAVAILABLE_BATCH_CREATE: RedeemBatchCreateResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
}

/** 渠道配置导入未接通：明确分类 unavailable，不伪造逐渠道成功回执。 */
const UNAVAILABLE_CHANNEL_CONFIG_IMPORT: ChannelConfigImportResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
}

/** 未接通批量核对：空汇总，不造假成功条目。 */
const EMPTY_BULK_RESOLVE: BillingBulkResolveResult = {
  resolved: 0,
  settled: 0,
  refunded: 0,
  failedCount: 0,
  skipped: 0,
  failed: [],
}

const NULL_PROBE: Promise<AdminStorageProbe | null> = Promise.resolve(null)
const NULL_STATS: Promise<AdminStorageResourceStats | null> = Promise.resolve(null)
const NULL_PLATFORM_CONFIG: Promise<AdminPlatformStorageConfig | null> = Promise.resolve(null)
const NULL_PLATFORM_PROBE: Promise<AdminPlatformStorageProbe | null> = Promise.resolve(null)

let instance: AdminPorts | null = null

export function createUnavailableAdminPorts(): AdminPorts {
  if (instance !== null) return instance

  const emptyPage = async () => EMPTY_PAGE
  const nullRow = async () => null
  const nullBlob = async () => null
  const unavailableBlob = async (): Promise<Blob> => {
    throw UNAVAILABLE_FAILURE
  }

  instance = {
    listUsers: emptyPage,
    getUserDetail: async () => null,
    createUser: async () => UNAVAILABLE_ACTION,
    updateUser: async () => UNAVAILABLE_ACTION,
    disableUser: async () => UNAVAILABLE_ACTION,
    bulkDisableUsers: async () => EMPTY_BULK_DISABLE,
    // 推广人联动读轴未接通回退：不伪造推广数据或策略快照。
    getAdminPromoter: async () => null,
    getAffiliateSettings: async () => null,
    // 注册 / 签到赠送策略未接通回退：读轴 null、写轴 unavailable，不造假默认赠送额度。
    getAffiliateBonusPolicy: async () => null,
    saveAffiliateBonusPolicy: async () => UNAVAILABLE_WRITE,
    resetAffiliateBonusPolicy: async () => UNAVAILABLE_WRITE,
    listUserGroups: emptyPage,
    createUserGroup: async () => UNAVAILABLE_ACTION,
    updateUserGroup: async () => UNAVAILABLE_ACTION,
    deleteUserGroup: async () => UNAVAILABLE_ACTION,
    listUserGroupChannels: async () => null,
    updateUserGroupChannels: async () => UNAVAILABLE_ACTION,
    listLoginLogs: emptyPage,
    listEmailLogs: emptyPage,
    // 反馈收件箱未接通回退：读轴返回 null（不当作空收件箱）、写轴返回 unavailable。
    listFeedbacks: async () => null,
    handleFeedback: async () => UNAVAILABLE_FEEDBACK_HANDLE,
    deleteFeedback: async () => UNAVAILABLE_FEEDBACK_HANDLE,
    // 系统性能只读轴未接通回退：完整快照分类失败、进程子集 null，不造假指标。
    getSystemPerformance: async () => UNAVAILABLE_PERFORMANCE,
    getSystemPerformanceProcess: nullRow,

    listChannels: emptyPage,
    listModels: emptyPage,
    // 协议目录未接通回退：空目录，不伪造协议行或能力声明。
    listProtocols: async () => [],
    listLogicalModels: async () => null,
    createLogicalModel: async () => UNAVAILABLE_WRITE,
    updateLogicalModel: async () => UNAVAILABLE_WRITE,
    archiveLogicalModel: async () => UNAVAILABLE_WRITE,
    publishLogicalRevision: async () => UNAVAILABLE_WRITE,
    getLogicalModelDetail: async () => null,
    saveLogicalRoute: async () => UNAVAILABLE_WRITE,
    deleteLogicalRoute: async () => UNAVAILABLE_WRITE,
    saveLogicalPriceSKU: async () => UNAVAILABLE_WRITE,
    deleteLogicalPriceSKU: async () => UNAVAILABLE_WRITE,
    simulateLogicalModel: async () => { throw UNAVAILABLE_FAILURE },
    listChannelHealth: async () => null,
    listChannelModelHealth: async () => null,
    toggleChannelModel: async () => UNAVAILABLE_WRITE,
    reorderChannels: async () => UNAVAILABLE_WRITE,
    reorderChannelModels: async () => UNAVAILABLE_WRITE,
    fetchUpstreamModels: nullRow,
    importUpstreamModels: async () => UNAVAILABLE_WRITE,
    probeChannelModel: nullRow,
    createChannel: async () => UNAVAILABLE_WRITE,
    updateChannel: async () => UNAVAILABLE_WRITE,
    deleteChannel: async () => UNAVAILABLE_WRITE,
    createChannelModel: async () => UNAVAILABLE_WRITE,
    updateChannelModel: async () => UNAVAILABLE_WRITE,
    deleteChannelModel: async () => UNAVAILABLE_WRITE,
    exportChannelsConfig: async () => null,
    importChannelsConfig: async () => UNAVAILABLE_CHANNEL_CONFIG_IMPORT,
    duplicateChannel: async () => UNAVAILABLE_WRITE,
    updateConcurrencyLimit: async () => UNAVAILABLE_WRITE,
    toggleChannel: async () => UNAVAILABLE_WRITE,
    listChannelModelsByChannel: async () => [],
    // 规格价格档与批量写轴未接通回退：读轴抛错，写轴分类化 unavailable，不造假价格或行数。
    listPriceTiers: async () => {
      throw new Error('unavailable')
    },
    savePriceTier: async () => UNAVAILABLE_ACTION,
    deletePriceTier: async () => UNAVAILABLE_ACTION,
    batchDeleteChannelModels: async () => UNAVAILABLE_BATCH,
    batchRepriceChannelModels: async () => UNAVAILABLE_BATCH,
    batchUpdateChannelModelProtocol: async () => UNAVAILABLE_BATCH,

    listPayments: emptyPage,
    listCreditOperations: emptyPage,
    listRedemptionCodes: emptyPage,
listAffiliateCommissions: emptyPage,
    listPaymentReconciliations: emptyPage,
    listPaymentReconciliationItems: emptyPage,
    listRedeemCodes: emptyPage,
    listBillingOrders: emptyPage,
    exportPaymentOrdersCsv: unavailableBlob,
    exportPaymentRunsCsv: unavailableBlob,
    exportPaymentItemsCsv: unavailableBlob,
    runPaymentReconciliation: async () => UNAVAILABLE_RECONCILE,
    queryPaymentOrder: async () => UNAVAILABLE_ORDER,
    closePaymentOrder: async () => UNAVAILABLE_ORDER,
    refundPaymentOrder: async () => UNAVAILABLE_ORDER,
    // 支付渠道配置管理面未接通回退：读轴返回 null、写轴返回 unavailable，不造假配置或成功回执。
    listPaymentChannelCatalog: async () => null,
    listPaymentChannelConfigs: async () => null,
    getPaymentChannelConfig: async () => null,
    savePaymentChannelConfig: async () => UNAVAILABLE_WRITE,
    enablePaymentChannel: async () => UNAVAILABLE_WRITE,
    probePaymentChannel: async () => null,
    getPaymentSettings: async () => null,
    updatePaymentSettings: async () => UNAVAILABLE_WRITE,
    listPaymentProducts: async () => null,
    createPaymentProduct: async () => UNAVAILABLE_WRITE,
    updatePaymentProduct: async () => UNAVAILABLE_WRITE,
    activatePaymentProduct: async () => UNAVAILABLE_WRITE,
    disableRedemptionBatch: async () => UNAVAILABLE_WRITE,
    disableRedemptionCode: async () => UNAVAILABLE_WRITE,
    createRedeemBatch: async () => UNAVAILABLE_BATCH_CREATE,
    resolveBillingOrder: async () => UNAVAILABLE_WRITE,
    resolveBillingOrdersBatch: async () => EMPTY_BULK_RESOLVE,
    grantCredits: async () => UNAVAILABLE_WRITE,
    getCreditPolicy: async () => null,
    saveCreditPolicy: async () => UNAVAILABLE_WRITE,
    resetCreditPolicy: async () => UNAVAILABLE_WRITE,
    // 成本/利润概览未接通回退：读轴返回 null，不当作空指标冒充事实。
    getOrderMetrics: async (): Promise<AdminOrderMetrics | null> => null,
    getActivityMetrics: async (): Promise<AdminActivityMetrics | null> => null,
    // 用户详情分域读轴未接通回退：空账户集合 / null 分页，不造假积分、任务或审计数据。
    getUserCreditAccounts: async () => [],
    getUserLedger: async () => null,
    getUserTasks: async () => null,
    getUserAuditEvents: async () => null,

    listWorkbenchTools: emptyPage,
    listSkills: emptyPage,
    getAdminSkill: async () => null,
    updateAdminSkill: async () => UNAVAILABLE_MUTATION,
    updateAdminSkillStatus: async () => UNAVAILABLE_MUTATION,
    deleteAdminSkill: async () => UNAVAILABLE_ACTION,
    readAdminSkillFiles: async () => null,
    saveAdminSkillFiles: async () => UNAVAILABLE_MUTATION,
    getAdminCuration: async () => null,
    updateAdminCuration: async () => UNAVAILABLE_MUTATION,
    getAgentSkillDefaults: async () => null,
    updateAgentSkillDefaults: async () => UNAVAILABLE_MUTATION,
    listSkillCategories: emptyPage,

    getPolicySetting: nullRow,
    savePolicySetting: async () => UNAVAILABLE_WRITE,
    getEmailConfig: nullRow,
    saveEmailConfig: async () => UNAVAILABLE_WRITE,
    sendTestEmail: async () => UNAVAILABLE_WRITE,
    listStorageResources: emptyPage,
    deleteStorageResources: async () => EMPTY_DELETE_SUMMARY,
    testStorageConnection: () => NULL_PROBE,
    getPlatformStorageConfig: () => NULL_PLATFORM_CONFIG,
    savePlatformStorageConfig: async () => UNAVAILABLE_WRITE,
    testPlatformStorageConfig: () => NULL_PLATFORM_PROBE,
    storageStats: () => NULL_STATS,
    readStorageResourceFile: nullBlob,
    listOffloadJobs: async () => EMPTY_JOB_PAGE,
    listDeletionJobs: async () => EMPTY_JOB_PAGE,
    getUserStorageOverview: nullRow,
    issueUserStorageGrant: async () => UNAVAILABLE_WRITE,
    revokeUserStorageGrant: async () => UNAVAILABLE_WRITE,
    // 存储配额策略未接通回退：读轴返回 null、写轴返回 unavailable，不造假默认策略。
    getStorageQuotaPolicy: nullRow,
    saveStorageQuotaPolicy: async () => UNAVAILABLE_WRITE,
    resetStorageQuotaPolicy: async () => UNAVAILABLE_WRITE,
    // 任务运行策略未接通回退：读轴返回 null、写轴返回 unavailable，不造假默认策略。
    getTaskPolicy: nullRow,
    saveTaskPolicy: async () => UNAVAILABLE_WRITE,
    resetTaskPolicy: async () => UNAVAILABLE_WRITE,
    // 身份运行策略未接通回退：读轴返回 null、写轴返回 unavailable，不造假默认策略。
    getIdentityPolicy: nullRow,
    saveIdentityPolicy: async () => UNAVAILABLE_WRITE,
    resetIdentityPolicy: async () => UNAVAILABLE_WRITE,
    // 系统默认模型未接通回退：读轴返回 null、写轴返回 unavailable，不造假槽位或成功回执。
    getModelDefaults: nullRow,
    saveModelDefault: async () => UNAVAILABLE_WRITE,
    // 资产运行策略未接通回退：读轴返回 null、写轴返回 unavailable，不造假默认策略。
    getAssetsPolicy: nullRow,
    saveAssetsPolicy: async () => UNAVAILABLE_WRITE,
    resetAssetsPolicy: async () => UNAVAILABLE_WRITE,

    listAnnouncements: emptyPage,
    listBannerAnnouncements: emptyPage,
    createAnnouncement: async () => UNAVAILABLE_WRITE,
    updateAnnouncement: async () => UNAVAILABLE_WRITE,
    closeAnnouncement: async () => UNAVAILABLE_WRITE,
    createBanner: async () => UNAVAILABLE_WRITE,
    updateBanner: async () => UNAVAILABLE_WRITE,
    deleteBanner: async () => UNAVAILABLE_WRITE,
    listAgentLessons: emptyPage,

    getAnalyticsOverview: async () => null,
    listAnalyticsLogs: emptyPage,
    getCallLogDetail: nullRow,
    getCallLogStats: async (): Promise<AnalyticsLogStats | null> => null,
    readCallLogMedia: nullBlob,
    exportCallLogsCsv: nullBlob,
    // 媒体恢复 / URL 转存 / 上游任务查询链路未接通回退：归一为 null，不伪造成功回执或任务快照。
    recoverCallLogMedia: async () => null,
    recoverCallLogUrl: async () => null,
    recoverCallLogMediaBatch: async () => null,
    queryCallLogUpstreamTask: async (): Promise<CallLogUpstreamTaskOutcome> => ({
      ok: false,
      reason: 'unavailable',
    }),
    queryCallLogUpstreamTaskBatch: async () => null,
    // 服务商目录向导未接通回退：读 / 校验 / 安装均返回分类化 unavailable。
    getProviderCatalog: async () => ({ ok: false, ...UNAVAILABLE_PROVIDER_CATALOG }),
    refreshProviderCatalog: async () => ({ ok: false, ...UNAVAILABLE_PROVIDER_CATALOG }),
    verifyProviderCatalogKey: async () => ({ ok: false, ...UNAVAILABLE_PROVIDER_CATALOG }),
    installProviderCatalog: async () => ({ ok: false, ...UNAVAILABLE_PROVIDER_CATALOG }),
  }
  return instance
}
