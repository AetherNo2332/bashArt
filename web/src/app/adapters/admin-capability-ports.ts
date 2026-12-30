import type {
  AffiliateAdminPolicyPort,
  AffiliateAdminPort,
  AffiliateAdminPromoterPort,
  AffiliateSettingsPort,
} from '@/capabilities/affiliate'
import { toFiniteNumber } from '@/foundation/normalize'
import type {
  AdminDeletionJob,
  AdminDeletionSummary,
  AdminOffloadJob,
  AdminOffloadSummary,
  AdminReference as AssetAdminReference,
  AdminResource,
  AdminResourceFilter,
  AdminResourceStat,
  AdminStorageProbe,
  AdminStorageStats,
  AssetAdminPort,
  AssetsPolicyAdminPort,
} from '@/capabilities/assets'
import type {
  StorageQuotaAdminReadPort,
  StorageQuotaAdminWritePort,
  StorageQuotaGrant,
  StorageQuotaOverview,
  StorageQuotaPolicyAdminPort,
} from '@/capabilities/storage-quota'
import type { AuditEntry, AuditLogPort } from '@/capabilities/audit'
import {
  BILLING_POLICY_SHAPES,
  type BillingAdminAccountsPort,
  type BillingAdminReadPort,
} from '@/capabilities/billing'
import type { TaskAdminReadPort, TaskPolicyAdminPort } from '@/capabilities/task/ports'
import type { IdentityActivityAdminPort, IdentityPolicyAdminPort } from '@/capabilities/identity/ports'
import type {
  AnnouncementDTO,
  AnnouncementsAdminPort,
  AnnouncementsError,
  BannerDTO,
} from '@/capabilities/announcements'
import type {
  GroupOverrideWire,
  GroupDirectoryAdminPort,
  LogicalModelAdminDetailPort,
  LogicalModelAdminPort,
  LogicalModelAdminWritePort,
  LogicalModelDefaultsAdminPort,
  AdminLogicalModelDetailDTO,
  LogicalModelSimulationIntentDTO,
  LogicalModelSimulationResultDTO,
  LogicalModelSimulationPort,
  UserGroup,
} from '@/capabilities/logicalmodel'
import type {
  AdminDirectoryPort,
  AdminUserDetailWire,
  IdentityActivityMetricsWire,
  IdentityActivityPeriodWire,
  IdentityActivityTrendDayWire,
} from '@/capabilities/identity'
import type { SkillsAdminConfigPort, SkillsAdminPort } from '@/capabilities/skills'
import type {
  ChannelAdminPort,
  ChannelAdminWorkspacePort,
  ChannelAdminError,
  CallLogAdminReadPort,
  CallLogAdminRecoveryPort,
  CallLogAnalytics,
  CallLogAnalyticsFailureStat,
  CallLogAnalyticsKpi,
  CallLogAnalyticsModelStat,
  CallLogAnalyticsTrendPoint,
  CallLogAnalyticsUserStat,
  CallLogMediaRecoveryBatchRequestDTO,
  CallLogMediaRecoveryBatchResultDTO,
  CallLogMediaRecoveryReceiptDTO,
  CallLogMediaRecoveryRequestDTO,
  CallLogMediaRecoveryResultDTO,
  CallLogUrlRecoveryRequestDTO,
  CallLogQuery,
  CallLogQueryUpstreamBatchRequestDTO,
  CallLogQueryUpstreamInputDTO,
  CallLogQueryUpstreamReceiptDTO,
  CallLogQueryUpstreamResultDTO,
  CallLogRecord,
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  AdminPriceTierDTO,
  ChannelModelTagDTO,
  ChannelModelWriteDTO,
  ChannelWriteDTO,
  ChannelTransferFileDTO,
  ChannelTransferResultDTO,
  PriceTierSelectorDTO,
  UpstreamCandidateDTO,
} from '@/capabilities/channeladmin'
import { CALL_LOG_OPERATIONS, type CallLogOperation } from '@/capabilities/channeladmin'
import type { MailAdminPort, MailError } from '@/capabilities/mail'
import type { ObservabilitySnapshotPort } from '@/capabilities/observability'
import type { FeedbackAdminPort } from '@/capabilities/feedback'
import type {
  ProviderCatalogError,
  ProviderCatalogInstallInputDTO,
  ProviderCatalogPort,
  ProviderCatalogViewDTO,
  ProviderCatalogVerifyResultDTO,
  ProviderCatalogInstallResultDTO,
} from '@/capabilities/providercatalog'
import type {
  ProtocolCatalogPort,
  ProtocolListQuery,
  ProtocolMetadataDTO,
} from '@/capabilities/protocol'
import type { WorkbenchAdapter, WorkbenchToolDTO } from '@/capabilities/workbench'
import {
  bonusPolicyWireToSnapshot,
  channelFromRow,
  commissionRecordToRow,
  resolveGrantStatus,
} from '@/features/admin'
import {
  POLICY_SETTING_SHAPES,
  policyShapeToRow,
  policyShapeToValue,
  type MaskedPlatformStorageConfig,
  type PlatformStorageAdminPort,
  type PlatformStorageConfigInput,
  type PlatformStorageProbeVerdict,
  type PolicySetting,
  type PolicySettingsAdminPort,
  type PolicySettingsError,
  type PolicyShape,
} from '@/capabilities/policysettings'
import type {
  AdminActionResult,
  AdminBatchResult,
  AdminBulkDisableResult,
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminChannelPricePatch,
  AdminChannelRecord,
  AdminChannelModelRecord,
  AdminDeleteSummary,
  AdminPriceTierRecord,
  AdminListPage,
  AdminLoginLogQuery,
  AdminEmailLogQuery,
  AdminReference,
  AdminPorts,
  UserPorts,
  UserUnavailable,
  UserGroupPorts,
  UserGroupUnavailable,
  UserInspectionPorts,
  UserInspectionUnavailable,
  AffiliatePorts,
  AffiliateUnavailable,
  AuditPorts,
  MailPorts,
  MailUnavailable,
  ProviderPorts,
  ProviderUnavailable,
  ProviderProbePorts,
  ProviderProbeUnavailable,
  ModelCatalogPorts,
  ModelCatalogUnavailable,
  LogicalSimulationPorts,
  PaymentOrderPorts,
  PaymentChannelPorts,
  BillingPorts,
  SkillToolPorts,
  AdminAgentSkillDefaultsResult,
  AdminAgentSkillDefaultsSnapshot,
  AdminAgentSkillDefaultsUpdateDraft,
  AdminFailure,
  AdminSkillCurationResult,
  AdminSkillCurationSnapshot,
  AdminSkillCurationUpdateDraft,
  AdminSkillDefaultScope,
  AdminSkillDetail,
  AdminSkillDetailResult,
  AdminSkillFilesResult,
  AdminSkillFilesSaveResult,
  AdminSkillQuery,
  AdminSkillSaveFilesDraft,
  AdminSkillStatus,
  AdminSkillSummary,
  AdminSkillSummaryResult,
  AdminSkillUpdateDraft,
  PolicySettingPorts,
  PolicySettingUnavailable,
  AssetResourcePorts,
  AssetResourceUnavailable,
  AssetJobPorts,
  AssetJobUnavailable,
  PlatformStoragePorts,
  PlatformStorageUnavailable,
  StorageQuotaPorts,
  StorageQuotaUnavailable,
  StorageQuotaPolicyPorts,
  StorageQuotaPolicyUnavailable,
  TaskPolicyPorts,
  TaskPolicyUnavailable,
  IdentityPolicyPorts,
  IdentityPolicyUnavailable,
  IdentityActivityPorts,
  IdentityActivityUnavailable,
  ModelDefaultsPorts,
  ModelDefaultsUnavailable,
  ModelBatchPorts,
  PriceTierPorts,
  AssetsPolicyPorts,
  AssetsPolicyUnavailable,
  AnnouncementPorts,
  AnalyticsPorts,
  AnalyticsUnavailable,
  SystemPerformancePorts,
  SystemPerformanceUnavailable,
  FeedbackAdminPorts,
  FeedbackUnavailable,
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
  AdminRow,
  AdminStorageGrantDraft,
  AdminStorageGrantRow,
  AdminStorageQuotaPolicy,
  AdminStorageQuotaPolicySnapshot,
  AdminTaskPolicy,
  AdminTaskPolicySnapshot,
  AdminIdentityPolicy,
  AdminIdentityPolicySnapshot,
  AdminActivityMetrics,
  AdminActivityPeriod,
  AdminModelDefaultsView,
  AdminAssetsPolicy,
  AdminAssetsPolicySnapshot,
  AdminPerformanceSnapshotResult,
  AdminProcessSnapshot,
  AdminFeedbackQuery,
  AdminFeedbackPage,
  AdminFeedbackHandleDraft,
  AdminFeedbackHandleResult,
  AdminStorageJobQuery,
  AdminStorageJobRow,
  AdminStorageOverviewView,
  AdminStorageProbe as AdminProbeSummary,
  AdminStorageResourceQuery,
  AdminStorageResourceStats,
  AnalyticsFailureStat,
  AnalyticsKpi,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  CallLogRecoveryBatchResult,
  CallLogRecoveryDraft,
  CallLogRecoveryReceipt,
  CallLogUpstreamTask,
  CallLogUpstreamTaskBatchResult,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskFailureReason,
  CallLogUpstreamTaskOutcome,
  CallLogUpstreamTaskReceipt,
  CallLogUrlRecoveryDraft,
  AnalyticsModelStat,
  AnalyticsOverview,
  AnalyticsTrendPoint,
  AnalyticsUserStat,
  AdminUserDetailView,
  AdminUserDraft,
  AdminUserGroupDraft,
  AdminAffiliateCommissionQuery,
  AdminAffiliateBonusPolicy,
  AdminAffiliateBonusPolicySnapshot,
  AdminUserQuery,
  AdminUserUpdateDraft,
  AdminWriteResult,
  AnnouncementWriteInput,
  AdminAnnouncementQuery,
  AdminBannerQuery,
  BannerWriteInput,
  ChannelModelWriteInput,
  ChannelWriteInput,
  ProbeRow,
  UpstreamCandidateRow,
} from '@/features/admin'

/** 渠道配置导入回执域类型：由门面已导出的 AdminPorts 签名派生，避免越写域改 features/admin/index.ts。 */
type ChannelConfigImportResult = Awaited<ReturnType<AdminPorts['importChannelsConfig']>>

/**
 * 管理端推广者 / 推广策略视图：形状由门面 AffiliatePorts 端口签名派生，
 * 字段清单归 features/admin 域类型所有，本装配层不另手抄字段表。
 */
export type AdminPromoterView = NonNullable<Awaited<ReturnType<AffiliatePorts['getAdminPromoter']>>>
export type AdminAffiliateSettingsView = NonNullable<Awaited<ReturnType<AffiliatePorts['getAffiliateSettings']>>>

/**
 * 管理端用户维度只读视图：形状由门面 UserInspectionPorts 端口签名派生，
 * 字段清单归 features/admin 域类型所有，本装配层不深 import features 内部模块（§7.13 依赖方向）。
 */
export type AdminUserCreditAccountView = NonNullable<Awaited<ReturnType<UserInspectionPorts['getUserCreditAccounts']>>>[number]
export type AdminUserLedgerPageView = NonNullable<Awaited<ReturnType<UserInspectionPorts['getUserLedger']>>>
export type AdminUserLedgerEntryView = NonNullable<AdminUserLedgerPageView['entries']>[number]
export type AdminUserTaskPageView = NonNullable<Awaited<ReturnType<UserInspectionPorts['getUserTasks']>>>
export type AdminUserTaskItemView = NonNullable<AdminUserTaskPageView['items']>[number]
export type AdminUserAuditPageView = NonNullable<Awaited<ReturnType<UserInspectionPorts['getUserAuditEvents']>>>
export type AdminUserAuditEntryView = NonNullable<AdminUserAuditPageView['entries']>[number]

/** 逻辑模型写 / 详情相关域类型：同样从门面 AdminPorts 签名派生，不在装配层深 import 子模块。 */
type LogicalModelDraft = Parameters<AdminPorts['createLogicalModel']>[0]
type LogicalRevisionDraft = Parameters<AdminPorts['publishLogicalRevision']>[1]
type LogicalRouteDraft = Parameters<AdminPorts['saveLogicalRoute']>[0]
type LogicalPriceSKUDraft = Parameters<AdminPorts['saveLogicalPriceSKU']>[0]
type LogicalModelDetailView = NonNullable<Awaited<ReturnType<AdminPorts['getLogicalModelDetail']>>>
type LogicalSimulationIntent = Parameters<AdminPorts['simulateLogicalModel']>[1]
type LogicalSimulationResult = Awaited<ReturnType<AdminPorts['simulateLogicalModel']>>

/** 服务商目录向导域类型：从门面 AdminPorts 签名派生，避免越写域改 features/admin/index.ts。 */
type ProviderCatalogInstallDraft = Parameters<AdminPorts['installProviderCatalog']>[1]
type ProviderCatalogInstallReceipt = Extract<
  Awaited<ReturnType<AdminPorts['installProviderCatalog']>>,
  { ok: true }
>['receipt']
type ProviderCatalogFailure = Extract<
  Awaited<ReturnType<AdminPorts['installProviderCatalog']>>,
  { ok: false }
>
type ProviderCatalogFailureKind = ProviderCatalogFailure['kind']
type ProviderCatalogView = Extract<
  Awaited<ReturnType<AdminPorts['getProviderCatalog']>>,
  { ok: true }
>['catalog']
type ProviderCatalogVerifyResult = Extract<
  Awaited<ReturnType<AdminPorts['verifyProviderCatalogKey']>>,
  { ok: true }
>['result']

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `listUsers` ← identity 管理目录 `/admin/users`；
 * - `listUserGroups` ← logicalmodel `/admin/user-groups`；
 * - listLogicalModels ← logicalmodel /admin/logical-models（后台逻辑模型目录只读投影）；
 * - 逻辑模型目录写轴（create/update/archive/publish/saveRoute/saveSKU 及各自 delete）
 *   与详情读轴 ← logicalmodel 管理面（草稿与写 input 同形薄转发，详情 snake_case→域形状）；
 * - `listLoginLogs` ← audit 台账 `/admin/audit`（登录 / 登出 / 注册 / OAuth 事件复用）；
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（访问设置与推广返佣多键投影、
 *   以及各能力包自持形状的策略键：`storage.system` / `allow_user_s3` / `response_interception` /
 *   `site_appearance` 归 policysettings，`auto_refund_enabled` 归 billing）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`；
 * - `getEmailConfig` / `saveEmailConfig` / `sendTestEmail` / `listEmailLogs` ← mail 能力包；
 * - 渠道 / 模型写轴、渠道健康读轴、逐模型健康读轴与调用日志读轴 ← channeladmin 能力包；
 * - `listWorkbenchTools` ← workbench 管理员全量工具目录 `/api/workbench/admin/tools`；
 * - `listProtocols` ← protocol 协议目录只读出口 `/admin/protocols`（DTO 同形薄转发）；
 * - `getUserStorageOverview` / `issueUserStorageGrant` / `revokeUserStorageGrant`
 *   ← storage-quota 能力包 `/storage-quota/admin/users/{id}/storage*`（配额 / 账本轴已迁出 assets）。
 * 其余能力轴沿用 fallback（未接通回退，不伪造成功）。
 */

// ── 访问设置多键投影 ──────────────────────────────────────────────────────────

/** access 投影涉及的后端 policysettings 键（读轴 / 写轴共用顺序）。 */
const ACCESS_KEYS = [
  'sms_email_registration',
  'require_email_on_register',
  'verification_code_enabled',
  'login_mode',
  'agreement_title',
  'agreement_content',
  'linuxdo_enabled',
  'linuxdo_oauth',
  'email_domain_whitelist',
] as const

/** 每键真实 revision 的内部映射行键；不进表单草稿字段，写轴按它传 expectedRevision。 */
const POLICY_REVISION_MAP_KEY = 'revisionByKey'

/** 后端设置值解析为普通对象；非对象 / 数组 / null 退化为空对象。 */
function valueObject(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function asBoolean(value: unknown): boolean {
  return value === true || value === '1'
}

/** 平台存储 masked 投影 → admin 域形状；只做 DTO 翻译，不重写后端规则。 */
function platformConfigToAdmin(wire: MaskedPlatformStorageConfig): AdminPlatformStorageConfig {
  return {
    driver: wire.driver,
    bucket: wire.bucket,
    endpoint: wire.endpoint,
    region: wire.region,
    pathPrefix: wire.pathPrefix,
    publicBaseURL: wire.publicBaseURL,
    cdnBaseURL: wire.cdnBaseURL,
    cdnAuthMode: wire.cdnAuthMode,
    requireCDN: wire.requireCDN,
    allowPrivateProxy: wire.allowPrivateProxy,
    pathStyle: wire.pathStyle,
    s3Preset: wire.s3Preset,
    hasAccessKeySecret: wire.hasAccessKeySecret,
    hasSessionToken: wire.hasSessionToken,
    testedDigest: wire.testedDigest,
    testedAt: wire.testedAt,
    revision: wire.revision,
    updatedBy: wire.updatedBy,
    updatedAt: wire.updatedAt,
  }
}

/** admin 域草稿 → 平台存储提交草稿；凭证留空由后端保留既有密封凭证。 */
function platformDraftToInput(draft: AdminPlatformStorageDraft): PlatformStorageConfigInput {
  return {
    driver: draft.driver,
    bucket: draft.bucket,
    endpoint: draft.endpoint,
    region: draft.region,
    pathPrefix: draft.pathPrefix,
    publicBaseURL: draft.publicBaseURL,
    cdnBaseURL: draft.cdnBaseURL,
    cdnAuthMode: draft.cdnAuthMode,
    requireCDN: draft.requireCDN,
    allowPrivateProxy: draft.allowPrivateProxy,
    pathStyle: draft.pathStyle,
    s3Preset: draft.s3Preset,
    accessKeyID: draft.accessKeyID,
    accessKeySecret: draft.accessKeySecret,
    sessionToken: draft.sessionToken,
  }
}

/** 自检结论 wire → admin 域形状；reason 透传后端稳定判定。 */
function platformVerdictToAdmin(verdict: PlatformStorageProbeVerdict): AdminPlatformStorageProbe {
  return {
    ok: verdict.ok,
    reason: verdict.reason,
    message: verdict.message,
    digest: verdict.digest,
    bytes: verdict.bytes,
    testedAt: verdict.testedAt,
  }
}

/** 访问设置读取：跨多个 policysettings 键投影成一张表单草稿行；每键真实 revision 留在内部映射。 */
async function readAccess(policySettings: PolicySettingsAdminPort): Promise<AdminRow> {
  const settings = await Promise.all(ACCESS_KEYS.map((key) => policySettings.get(key)))
  const byKey = new Map<string, PolicySetting>()
  const revisionByKey: Record<string, number> = {}
  for (const setting of settings) {
    if (setting === null) continue
    byKey.set(setting.key, setting)
    revisionByKey[setting.key] = setting.revision
  }
  const registration = byKey.get('sms_email_registration')
  const requireEmail = byKey.get('require_email_on_register')
  const useVerificationCode = byKey.get('verification_code_enabled')
  const loginMode = byKey.get('login_mode')
  const agreementTitle = byKey.get('agreement_title')
  const agreementContent = byKey.get('agreement_content')
  const linuxdoEnabled = byKey.get('linuxdo_enabled')
  const linuxdoConfig = byKey.get('linuxdo_oauth')
  const domains = byKey.get('email_domain_whitelist')
  const cfg = valueObject(linuxdoConfig?.value)
  const domainList = Array.isArray(domains?.value) ? domains.value : []
  return {
    registrationEnabled: asBoolean(registration?.value),
    requireEmail: asBoolean(requireEmail?.value),
    useVerificationCode: asBoolean(useVerificationCode?.value),
    loginMode: asString(loginMode?.value) || 'modal',
    agreementTitle: asString(agreementTitle?.value),
    agreementContent: asString(agreementContent?.value),
    linuxdoEnabled: asBoolean(linuxdoEnabled?.value),
    linuxdoClientAuthMethod: asString(cfg.client_auth_method),
    linuxdoClientId: asString(cfg.client_id),
    // 回显只说“已配置”；已存 secret 永不进草稿行（服务端也只返回该布尔）。
    linuxdoHasClientSecret: cfg.has_client_secret === true,
    linuxdoAuthorizationUrl: asString(cfg.authorization_url),
    linuxdoTokenUrl: asString(cfg.token_url),
    linuxdoUserInfoUrl: asString(cfg.user_info_url),
    linuxdoRedirectUrl: asString(cfg.redirect_url),
    linuxdoScopes: asString(cfg.scopes),
    linuxdoSubjectField: asString(cfg.subject_field),
    linuxdoUsernameField: asString(cfg.username_field),
    linuxdoDisplayNameField: asString(cfg.display_name_field),
    linuxdoEmailField: asString(cfg.email_field),
    linuxdoAvatarField: asString(cfg.avatar_field),
    allowedDomains: domainList.map(asString).filter(Boolean).join(', '),
    [POLICY_REVISION_MAP_KEY]: revisionByKey,
  }
}

/** 访问设置保存：草稿行拆回标量键与 Linux.do 连接对象；逐键带读到的真实 revision 做 CAS。 */
async function saveAccess(
  policySettings: PolicySettingsAdminPort,
  draft: AdminRow,
  expectedByKey?: Record<string, number>,
): Promise<AdminWriteResult> {
  // secret 只存不回显：草稿里的 linuxdoClientSecret 默认空串，只有用户输入了
  // 非空值才放进 wire 对象；留空时后端保留既有 secret。其余字段按非空值组装，
  // 若一个 linuxdo 字段都没有，就不写 linuxdo_oauth 键（空对象会被后端 Validate 拒绝）。
  const linuxdoConfig: Record<string, string> = {}
  const linuxdoFields: ReadonlyArray<[string, string]> = [
    ['client_secret', 'linuxdoClientSecret'],
    ['client_auth_method', 'linuxdoClientAuthMethod'],
    ['client_id', 'linuxdoClientId'],
    ['authorization_url', 'linuxdoAuthorizationUrl'],
    ['token_url', 'linuxdoTokenUrl'],
    ['user_info_url', 'linuxdoUserInfoUrl'],
    ['redirect_url', 'linuxdoRedirectUrl'],
    ['scopes', 'linuxdoScopes'],
    ['subject_field', 'linuxdoSubjectField'],
    ['username_field', 'linuxdoUsernameField'],
    ['display_name_field', 'linuxdoDisplayNameField'],
    ['email_field', 'linuxdoEmailField'],
    ['avatar_field', 'linuxdoAvatarField'],
  ]
  for (const [field, rowKey] of linuxdoFields) {
    const value = asString(draft[rowKey]).trim()
    if (value) linuxdoConfig[field] = value
  }

  const domainWhitelist = asString(draft.allowedDomains)
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean)

  const writes: Array<[string, unknown]> = [
    ['sms_email_registration', asBoolean(draft.registrationEnabled)],
    ['require_email_on_register', asBoolean(draft.requireEmail)],
    ['verification_code_enabled', asBoolean(draft.useVerificationCode)],
    ['login_mode', asString(draft.loginMode) || 'modal'],
    ['agreement_title', asString(draft.agreementTitle)],
    ['agreement_content', asString(draft.agreementContent)],
    ['linuxdo_enabled', asBoolean(draft.linuxdoEnabled)],
    ['email_domain_whitelist', domainWhitelist],
  ]
  if (Object.keys(linuxdoConfig).length > 0) {
    // 保持 linuxdo_oauth 在 linuxdo_enabled 之后、白名单之前的既有写入顺序。
    writes.splice(writes.length - 1, 0, ['linuxdo_oauth', linuxdoConfig])
  }

  const storedRevisions: number[] = []
  for (const [key, value] of writes) {
    try {
      const stored = await policySettings.set(key, value, expectedByKey?.[key])
      storedRevisions.push(stored.revision)
    } catch (err) {
      const classified = err as Partial<PolicySettingsError>
      const kind = typeof classified.kind === 'string' ? classified.kind : 'unknown'
      const message = typeof classified.message === 'string' ? classified.message : ''
      // 标明冲突 / 失败键，便于上层定位；分类 kind 仍由后端 sentinel 决定。
      return { ok: false, kind, message: `${key}: ${message}` }
    }
  }
  // 回执 revision 取各键存储 revision 的最大值（多键投影约定；下次读轴刷新逐键基线）。
  const revision = storedRevisions.length > 0 ? Math.max(...storedRevisions) : null
  return { ok: true, key: 'access', revision }
}

// ── 推广返佣设置多键投影（affiliate.*）──────────────────────────────────────────

/** affiliate.* 三键的固定顺序；key 含点号，policysettings 的 key 路由与校验均接受点号。 */
const REFERRAL_SETTINGS_KEYS = [
  'affiliate.enabled',
  'affiliate.mode',
  'affiliate.rate_bps',
] as const

const REFERRAL_SETTINGS_SCOPE = 'referral-settings'

/**
 * 推广设置读取：三个 policysettings 键投影成一张表单行，每键真实 revision 留在内部映射。
 * 缺行时按后端 affiliate 策略的 fail-closed 口径展示（disabled / all / rate 空），不伪造默认比率。
 */
async function readReferralSettings(policySettings: PolicySettingsAdminPort): Promise<AdminRow> {
  const settings = await Promise.all(REFERRAL_SETTINGS_KEYS.map((key) => policySettings.get(key)))
  const byKey = new Map<string, PolicySetting>()
  const revisionByKey: Record<string, number> = {}
  for (const setting of settings) {
    if (setting === null) continue
    byKey.set(setting.key, setting)
    revisionByKey[setting.key] = setting.revision
  }
  const rate = byKey.get('affiliate.rate_bps')?.value
  return {
    affiliateEnabled: asBoolean(byKey.get('affiliate.enabled')?.value),
    affiliateMode: asString(byKey.get('affiliate.mode')?.value) || 'all',
    // 缺行 / 非数值时留空由表单校验拦截，不把缺失比率静默当成 0。
    affiliateRateBps: typeof rate === 'number' && Number.isFinite(rate) ? rate : null,
    [POLICY_REVISION_MAP_KEY]: revisionByKey,
  }
}

/**
 * 推广设置保存：草稿行拆回三个标量键并逐键带读到的真实 revision 做 CAS。
 * 任一键失败即返回带键名的分类结果（与 access 多键保存同口径，不伪造部分成功）。
 */
async function saveReferralSettings(
  policySettings: PolicySettingsAdminPort,
  draft: AdminRow,
  expectedByKey?: Record<string, number>,
): Promise<AdminWriteResult> {
  const rate = draft.affiliateRateBps
  if (typeof rate !== 'number' || !Number.isFinite(rate)) {
    return { ok: false, kind: 'invalid', message: 'affiliate.rate_bps: must be a number' }
  }
  const writes: Array<[string, unknown]> = [
    ['affiliate.enabled', asBoolean(draft.affiliateEnabled)],
    ['affiliate.mode', asString(draft.affiliateMode) || 'all'],
    ['affiliate.rate_bps', rate],
  ]
  const storedRevisions: number[] = []
  for (const [key, value] of writes) {
    try {
      const stored = await policySettings.set(key, value, expectedByKey?.[key])
      storedRevisions.push(stored.revision)
    } catch (err) {
      const classified = err as Partial<PolicySettingsError>
      const kind = typeof classified.kind === 'string' ? classified.kind : 'unknown'
      const message = typeof classified.message === 'string' ? classified.message : ''
      return { ok: false, kind, message: `${key}: ${message}` }
    }
  }
  return {
    ok: true,
    key: REFERRAL_SETTINGS_SCOPE,
    revision: storedRevisions.length > 0 ? Math.max(...storedRevisions) : null,
  }
}

// ── 策略键形状表（形状元数据归各能力包，装配层只查表） ─────────────────────────

/**
 * scope → 策略键形状：条目全部由能力包自持（`policysettings` 的
 * `POLICY_SETTING_SHAPES` 与 `billing` 的 `BILLING_POLICY_SHAPES`），装配层只做合并，
 * 不写 key → 形状分支（守卫 G44）。
 */
const POLICY_SHAPE_BY_SCOPE: ReadonlyMap<string, PolicyShape> = new Map(
  [...POLICY_SETTING_SHAPES, ...BILLING_POLICY_SHAPES].map((shape) => [shape.scope, shape]),
)

function recordOf(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function stripRevision(draft: AdminRow): Record<string, unknown> {
  const value: Record<string, unknown> = {}
  for (const [key, entry] of Object.entries(draft)) {
    if (key === 'revision') continue
    value[key] = entry
  }
  return value
}

/** 未登记形状的扁平键：wire 字段与草稿行同名，原样摊入草稿行。 */
function passthroughRow(setting: PolicySetting): AdminRow {
  return { ...recordOf(setting.value), revision: setting.revision }
}

/** 管理面资源行 → AdminRow；列键与注册表声明一一对应。 */
function resourceToRow(item: AdminResource): AdminRow {
  return {
    id: item.id,
    user: item.user_id,
    userName: item.user_name ?? '',
    kind: item.kind,
    objectKey: item.object_key,
    width: item.width,
    height: item.height,
    durationMillis: item.duration_millis,
    storageLocation: item.storage_location,
    size: item.stored_bytes,
    time: item.created_at,
    mimeType: item.mime_type,
    sizeBytes: item.size_bytes,
    provider: item.provider,
    bucket: item.bucket,
    publicUrl: item.public_url,
    status: item.status,
    storageLocId: item.storage_loc_id,
  }
}

/** 公告 wire 行 → AdminRow；列键与编辑器预填字段一一对应。 */
function announcementToRow(item: AnnouncementDTO): AdminRow {
  return {
    id: item.id,
    title: item.title,
    status: item.status,
    time: item.published_at,
    level: item.level,
    pinned: item.pinned,
    content: item.content,
    imageResourceId: item.image_resource_id,
    revision: item.revision,
  }
}

/** 横幅 wire 行 → AdminRow；列键与编辑器预填字段一一对应。 */
function bannerToRow(item: BannerDTO): AdminRow {
  return {
    id: item.id,
    title: item.title,
    status: item.status,
    time: item.created_at,
    noticeType: item.notice_type,
    link: item.link,
    sortOrder: item.sort_order,
    startsAt: item.starts_at,
    endsAt: item.ends_at,
    titleRuns: item.title_runs.map((run) => ({
      text: run.text,
      font_size: run.font_size,
      font_weight: run.font_weight,
      font_family: run.font_family,
      color: run.color,
    })),
    revision: item.revision,
  }
}

/** admin 域公告写表单 → wire snake_case 载荷。 */
function announcementToWire(input: AnnouncementWriteInput) {
  return {
    title: input.title.trim(),
    content: input.content.trim(),
    image_resource_id: input.imageResourceId.trim(),
    level: input.level,
    pinned: input.pinned,
  }
}

/** admin 域横幅写表单 → wire snake_case 载荷；既有分段样式原样透传，不清零。 */
function bannerToWire(input: BannerWriteInput) {
  return {
    title: input.title.trim(),
    title_runs: input.titleRuns.map((run) => ({
      text: run.text,
      font_size: run.font_size,
      font_weight: run.font_weight,
      font_family: run.font_family,
      color: run.color,
    })),
    notice_type: input.noticeType,
    link: input.link.trim(),
    status: input.status,
    sort_order: input.sortOrder,
    starts_at: input.startsAt,
    ends_at: input.endsAt,
  }
}

/** 能力包分类错误 → admin 域写结果；不解析字符串、不吞失败。 */
function announcementsErrorToResult(err: unknown): AdminWriteResult {
  const classified = err as Partial<AnnouncementsError>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** 后台渠道行 → AdminRow；列键与注册表声明一一对应（name / protocol / status / time）。
 *  编辑表单所需的连接字段随行携带；凭证不回显。 */
function channelToRow(item: AdminChannelDTO): AdminRow {
  return {
    id: item.id,
    name: item.name,
    protocol: item.api_format || item.base_url,
    status: item.enabled,
    time: item.updated_at,
    apiFormat: item.api_format,
    baseUrl: item.base_url,
    concurrencyLimit: item.concurrency_limit,
    proxyUrl: item.proxy_url ?? '',
    models: item.models ?? [],
    catalogProviderId: item.catalog_provider_id ?? '',
    sortOrder: item.sort_order,
    revision: item.revision,
  }
}

/** 渠道模型快照行 → AdminRow；列键与注册表声明一一对应（name / scope / status / time）。
 *  编辑表单所需的定价 / 标签字段随行携带。 */
function channelModelToRow(item: AdminChannelModelDTO): AdminRow {
  return {
    id: item.channel_model_id,
    channelId: item.channel_id,
    channelName: item.channel_name,
    channelEnabled: item.channel_enabled,
    name: item.display_name || item.model_key,
    protocol: item.protocol,
    scope: item.capability,
    status: item.enabled,
    time: item.updated_at,
    modelKey: item.model_key,
    providerModelKey: item.provider_model_key ?? '',
    channelLabel: item.channel_label ?? '',
    tags: (item.tags ?? []).map((tag) => ({ text: tag.text, color: tag.color })),
    description: item.description ?? '',
    icon: item.icon ?? '',
    billingMode: item.billing_mode ?? '',
    unitPriceMicrocredits: item.unit_price_microcredits,
    inputTokenPriceMicrocredits: item.input_token_price_microcredits,
    outputTokenPriceMicrocredits: item.output_token_price_microcredits,
    cachedTokenPriceMicrocredits: item.cached_token_price_microcredits,
    cacheWriteTokenPriceMicrocredits: item.cache_write_token_price_microcredits,
    priceConfigured: item.price_configured,
    capabilityConfig: (item.capability_config as Record<string, unknown> | undefined) ?? {},
    priceVersion: item.price_version ?? 0,
    priceCurrency: item.price_currency ?? '',
    capabilityVersion: item.capability_version ?? 0,
    catalogModelKey: item.catalog_model_key ?? '',
    referenceVideoBilling: item.reference_video_billing ?? '',
    sortOrder: item.sort_order,
    revision: item.revision,
  }
}

/** 后端零值时间（`0001-01-01T00:00:00Z`）表示尚无失败记录，映射为空串而不是展示假日期。 */
function nonZeroTime(value: string): string {
  return value.startsWith('0001-01-01') ? '' : value
}

/** 渠道健康汇总 DTO → admin 域投影；字段一一搬运，不重算聚合。 */
function channelHealthFromDto(item: AdminChannelHealthDTO): AdminChannelHealth {
  return {
    channelId: item.channel_id,
    channelName: item.channel_name,
    enabled: item.enabled,
    calls24h: item.calls_24h,
    success24h: item.success_24h,
    failure24h: item.failure_24h,
    calls7d: item.calls_7d,
    success7d: item.success_7d,
    failure7d: item.failure_7d,
    lastFailureAt: nonZeroTime(item.last_failure_at ?? ''),
    recentFailures: (item.recent_failures ?? []).map((failure) => ({
      modelKey: failure.model_key,
      failureCode: failure.failure_code,
      summary: failure.summary,
      createdAt: failure.created_at,
    })),
  }
}

/** 逐模型健康 DTO → admin 域投影；字段一一搬运，不重算聚合。omitempty 字段归一为 null / 空串 / 空数组。 */
function channelModelHealthFromDto(item: AdminChannelModelHealthDTO): AdminChannelModelHealth {
  return {
    channelId: item.channel_id,
    channelName: item.channel_name,
    modelKey: item.model_key,
    requests24h: item.requests_24h,
    succeeded24h: item.succeeded_24h,
    failed24h: item.failed_24h,
    successRate24h: item.success_rate_24h ?? null,
    requests7d: item.requests_7d,
    succeeded7d: item.succeeded_7d,
    failed7d: item.failed_7d,
    successRate7d: item.success_rate_7d ?? null,
    p95LatencyMs24h: item.p95_latency_ms_24h,
    recentResults: item.recent_results ?? [],
    lastErrorCode: item.last_error_code ?? '',
    lastFailedAt: item.last_failed_at ?? '',
    lastCalledAt: item.last_called_at ?? '',
  }
}

/** workbench 管理员工具目录行 → AdminRow；列键与注册表声明（name / kind / status）对应。 */
function workbenchToolToRow(tool: WorkbenchToolDTO): AdminRow {
  return {
    id: tool.id,
    name: tool.name,
    kind: tool.kind,
    status: tool.enabled ? 'enabled' : 'disabled',
    time: tool.updated_at,
  }
}

/** 上游候选 DTO → admin 行。 */
function candidateToRow(item: UpstreamCandidateDTO): UpstreamCandidateRow {
  return {
    modelKey: item.model_key,
    displayName: item.display_name,
    capability: item.capability,
    protocol: item.protocol,
  }
}

/** admin 行 → 上游候选 DTO。 */
function rowToCandidate(row: UpstreamCandidateRow): UpstreamCandidateDTO {
  return {
    model_key: row.modelKey,
    display_name: row.displayName,
    capability: row.capability,
    protocol: row.protocol,
  }
}

/** 渠道写草稿 → wire DTO；凭证留空不下发（后端 merge 保留旧值）。 */
function channelInputToDto(input: ChannelWriteInput): ChannelWriteDTO {
  return {
    name: input.name.trim(),
    sort_order: input.sortOrder ?? 0,
    base_url: input.baseUrl.trim(),
    api_format: input.apiFormat,
    concurrency_limit: input.concurrencyLimit,
    enabled: input.enabled,
    proxy_url: input.proxyUrl.trim() || undefined,
    models: input.models && input.models.length > 0 ? input.models : undefined,
    headers: input.headers && Object.keys(input.headers).length > 0 ? input.headers : undefined,
    api_key: input.apiKey || undefined,
    secret_key: input.secretKey || undefined,
  }
}

/** 模型写草稿 → wire DTO。 */
function channelModelInputToDto(input: ChannelModelWriteInput): ChannelModelWriteDTO {
  return {
    channel_id: input.channelId,
    model_key: input.modelKey.trim(),
    provider_model_key: input.providerModelKey.trim() || undefined,
    display_name: input.displayName.trim(),
    channel_label: input.channelLabel.trim() || undefined,
    tags: input.tags.length > 0 ? input.tags : undefined,
    description: input.description.trim() || undefined,
    sort_order: input.sortOrder,
    icon: input.icon.trim() || undefined,
    capability: input.capability,
    protocol: input.protocol,
    billing_mode: input.billingMode || undefined,
    unit_price_microcredits: input.unitPriceMicrocredits,
    input_token_price_microcredits: input.inputTokenPriceMicrocredits,
    output_token_price_microcredits: input.outputTokenPriceMicrocredits,
    cached_token_price_microcredits: input.cachedTokenPriceMicrocredits,
    cache_write_token_price_microcredits: input.cacheWriteTokenPriceMicrocredits,
    price_configured: input.priceConfigured,
    capability_config: Object.keys(input.capabilityConfig).length > 0 ? input.capabilityConfig : undefined,
    price_currency: input.priceCurrency?.trim() || undefined,
    catalog_model_key: input.catalogModelKey?.trim() || undefined,
    reference_video_billing: input.referenceVideoBilling?.trim() || undefined,
    enabled: input.enabled,
  }
}

const UNAVAILABLE_WRITE: AdminWriteResult = { ok: false, kind: 'unavailable', message: '' }
const UNAVAILABLE_ADMIN_ACTION: AdminActionResult = { ok: false, kind: 'unavailable', message: '' }
const UNAVAILABLE_ADMIN_BATCH: AdminBatchResult = { ok: false, kind: 'unavailable', message: '' }

/** 分类化适配器错误 → 写操作结果；不解析字符串判断成败。 */
function writeResultFromError(err: unknown): AdminWriteResult {
  const e = err as Partial<ChannelAdminError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? e.kind : 'unknown',
    message: typeof e.message === 'string' ? e.message : '',
  }
}

/** 渠道配置导入失败 → 分类回执；沿用 ChannelAdminError 的 kind / message 提取，不吞失败。 */
function configImportFailure(err: unknown): ChannelConfigImportResult {
  const e = err as Partial<ChannelAdminError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? e.kind : 'unknown',
    message: typeof e.message === 'string' ? e.message : '',
  }
}

/** 分类化适配器错误 → 动作写结果（无 revision 的动作轴）。 */
function actionResultFromError(err: unknown): AdminActionResult {
  const e = err as Partial<ChannelAdminError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? e.kind : 'unknown',
    message: typeof e.message === 'string' ? e.message : '',
  }
}

/** 分类化适配器错误 → 批量写结果（不伪造 affected 行数）。 */
function batchResultFromError(err: unknown): AdminBatchResult {
  const e = err as Partial<ChannelAdminError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? e.kind : 'unknown',
    message: typeof e.message === 'string' ? e.message : '',
  }
}

/** 规格价格档 wire DTO → admin 域投影；字段一一搬运。 */
function priceTierToRecord(item: AdminPriceTierDTO): AdminPriceTierRecord {
  return {
    id: item.id,
    channelModelId: item.channel_model_id,
    selectorKey: item.selector_key,
    selector: item.selector ?? {},
    resolution: item.resolution ?? '',
    videoSeconds: item.video_seconds ?? 0,
    providerModelKey: item.provider_model_key ?? '',
    billingMode: item.billing_mode ?? '',
    unitPriceMicrocredits: item.unit_price_microcredits,
    inputTokenPriceMicrocredits: item.input_token_price_microcredits,
    outputTokenPriceMicrocredits: item.output_token_price_microcredits,
    cachedTokenPriceMicrocredits: item.cached_token_price_microcredits,
    cacheWriteTokenPriceMicrocredits: item.cache_write_token_price_microcredits,
    costUnitPriceMicrocredits: item.cost_unit_price_microcredits,
    costInputTokenPriceMicrocredits: item.cost_input_token_price_microcredits,
    costOutputTokenPriceMicrocredits: item.cost_output_token_price_microcredits,
    costCachedTokenPriceMicrocredits: item.cost_cached_token_price_microcredits,
    costCacheWriteTokenPriceMicrocredits: item.cost_cache_write_token_price_microcredits,
    costConfigured: item.cost_configured,
    tokenPriceRulesEnabled: item.token_price_rules_enabled,
    tokenPriceRules: (item.token_price_rules as Record<string, unknown> | undefined) ?? null,
    referenceVideoUnitPriceMicrocredits: item.reference_video_unit_price_microcredits ?? 0,
    referenceVideoOutputTokenPriceMicrocredits: item.reference_video_output_token_price_microcredits ?? 0,
    priceConfigured: item.price_configured,
    enabled: item.enabled,
    priceVersion: item.price_version,
  }
}

/** admin 域规格价格档 → wire DTO；`selector_key` 原样透传，归一化归后端。 */
function priceTierFromRecord(tier: AdminPriceTierRecord): AdminPriceTierDTO {
  return {
    id: tier.id,
    channel_model_id: tier.channelModelId,
    selector_key: tier.selectorKey,
    selector: tier.selector as PriceTierSelectorDTO,
    resolution: tier.resolution || undefined,
    video_seconds: tier.videoSeconds || undefined,
    provider_model_key: tier.providerModelKey || undefined,
    billing_mode: tier.billingMode || undefined,
    unit_price_microcredits: tier.unitPriceMicrocredits,
    input_token_price_microcredits: tier.inputTokenPriceMicrocredits,
    output_token_price_microcredits: tier.outputTokenPriceMicrocredits,
    cached_token_price_microcredits: tier.cachedTokenPriceMicrocredits,
    cache_write_token_price_microcredits: tier.cacheWriteTokenPriceMicrocredits,
    cost_unit_price_microcredits: tier.costUnitPriceMicrocredits,
    cost_input_token_price_microcredits: tier.costInputTokenPriceMicrocredits,
    cost_output_token_price_microcredits: tier.costOutputTokenPriceMicrocredits,
    cost_cached_token_price_microcredits: tier.costCachedTokenPriceMicrocredits,
    cost_cache_write_token_price_microcredits: tier.costCacheWriteTokenPriceMicrocredits,
    cost_configured: tier.costConfigured,
    token_price_rules_enabled: tier.tokenPriceRulesEnabled,
    token_price_rules: tier.tokenPriceRules ?? undefined,
    reference_video_unit_price_microcredits: tier.referenceVideoUnitPriceMicrocredits,
    reference_video_output_token_price_microcredits: tier.referenceVideoOutputTokenPriceMicrocredits,
    price_configured: tier.priceConfigured,
    enabled: tier.enabled,
    price_version: tier.priceVersion,
  }
}

function toFilter(query?: AdminStorageResourceQuery): AdminResourceFilter | undefined {
  if (!query) return undefined
  return {
    user_id: query.userId,
    keyword: query.keyword,
    kind: query.kind,
    location: query.location,
    state: query.state,
    trashed: query.trashed,
    provider: query.provider,
    bucket: query.bucket,
    status: query.status,
    sort: query.sort,
    project_id: query.projectId,
    canvas_id: query.canvasId,
    scope_type: query.scopeType,
    scope_id: query.scopeId,
    user_query: query.userQuery,
    user_ids: query.userIds,
    page: query.page,
    page_size: query.pageSize,
  }
}

/** 资产能力包统计 DTO → 后台域统计摘要。 */
function statsToSummary(stats: AdminStorageStats): AdminStorageResourceStats {
  const toStat = (stat: AdminResourceStat) => ({
    key: stat.key,
    resources: stat.resources,
    storedBytes: stat.stored_bytes,
  })
  const toOffloadOutbox = (summary: AdminOffloadSummary) => ({
    pending: summary.pending,
    failed: summary.failed,
    pendingBytes: summary.pending_bytes ?? 0,
    oldestPending: summary.oldest_pending ?? '',
    lastErrorCode: summary.last_error_code ?? '',
  })
  const toDeletionOutbox = (summary: AdminDeletionSummary) => ({
    pending: summary.pending,
    failed: summary.failed,
    pendingBytes: 0,
    oldestPending: summary.oldest_pending ?? '',
    lastErrorCode: summary.last_error_code ?? '',
  })
  return {
    totalResources: stats.total_resources,
    totalStoredBytes: stats.total_stored_bytes,
    byKind: (stats.by_kind ?? []).map(toStat),
    byLocation: (stats.by_location ?? []).map(toStat),
    byProvider: (stats.by_provider ?? []).map(toStat),
    readyResources: stats.ready_resources ?? 0,
    uploadingResources: stats.uploading_resources ?? 0,
    blockedResources: stats.blocked_resources ?? 0,
    offload: toOffloadOutbox(stats.offload ?? { pending: 0, failed: 0, pending_bytes: 0, oldest_pending: '', last_error_code: '' }),
    deletion: toDeletionOutbox(stats.deletion ?? { pending: 0, failed: 0, oldest_pending: '', last_error_code: '' }),
    pendingOffload: stats.pending_offload,
    failedDeletion: stats.failed_deletion,
    readyCount: stats.ready_count ?? 0,
    logicalBytes: stats.logical_bytes ?? 0,
    physicalBytes: stats.physical_bytes ?? 0,
    localBytes: stats.local_bytes ?? 0,
    remoteBytes: stats.remote_bytes ?? 0,
  }
}

/** 卸载作业 → 域投影行；本地路径作为位置事实，空串表示无记录。 */
function offloadJobToRow(job: AdminOffloadJob): AdminStorageJobRow {
  return {
    id: job.id,
    resourceId: job.resource_id,
    userId: job.user_id,
    location: job.local_path,
    size: job.size,
    status: job.status,
    attempts: job.attempts,
    nextAttemptAt: job.next_attempt_at,
    lastError: job.last_error,
    createdAt: job.created_at,
    updatedAt: job.updated_at,
  }
}

/** 删除作业 → 域投影行；对象键作为位置事实，空串表示无记录。 */
function deletionJobToRow(job: AdminDeletionJob): AdminStorageJobRow {
  return {
    id: job.id,
    resourceId: job.resource_id,
    userId: job.user_id,
    location: job.object_key,
    size: 0,
    status: job.status,
    attempts: job.attempts,
    nextAttemptAt: job.next_attempt_at,
    lastError: job.last_error,
    createdAt: job.created_at,
    updatedAt: job.updated_at,
  }
}

/** 探测 DTO → 后台域结论；后端故障由调用方归一为 null。 */
function probeToSummary(probe: AdminStorageProbe): AdminProbeSummary {
  return {
    ok: probe.ok,
    message: probe.message,
    testedAt: probe.tested_at,
    digest: probe.digest,
    bytes: probe.bytes,
  }
}

/** 后端额度账本行 → admin 域投影；状态由纯求值器按当前时刻推导，不重算额度规则。 */
function grantToRow(grant: StorageQuotaGrant, now: Date): AdminStorageGrantRow {
  const startsAt = grant.startsAt ?? ''
  const expiresAt = grant.expiresAt ?? ''
  const revokedAt = grant.revokedAt ?? ''
  return {
    id: grant.id,
    userId: grant.userId,
    source: grant.source,
    productName: grant.productName,
    bytes: grant.bytes,
    durationDays: grant.durationDays,
    startsAt,
    expiresAt,
    revokedAt,
    revokedBy: grant.revokedBy,
    revokeReason: grant.revokeReason,
    referenceKey: grant.referenceKey,
    note: grant.note,
    createdBy: grant.createdBy,
    createdAt: grant.createdAt ?? '',
    status: resolveGrantStatus({ startsAt, expiresAt, revokedAt }, now),
  }
}

/** 后端管理员概览 → admin 域投影；账本行逐行映射，空集合保持空数组；状态事实由后端读路径派生，前端不重算。 */
function overviewToView(overview: StorageQuotaOverview, now: Date): AdminStorageOverviewView {
  return {
    userId: overview.userId,
    usedBytes: overview.usedBytes,
    reservedBytes: overview.reservedBytes,
    effectiveBytes: overview.effectiveBytes,
    baseBytes: overview.baseBytes,
    overLimit: overview.overLimit,
    overLimitSince: overview.overLimitSince ?? '',
    graceExpired: overview.graceExpired,
    readOnly: overview.readOnly,
    purchasedBytes: overview.purchasedBytes,
    nextExpiresAt: overview.nextExpiresAt ?? '',
    grants: overview.grants.map((grant) => grantToRow(grant, now)),
  }
}

/** 配额账本轴分类错误归一为写操作失败结果；不解析字符串、不吞失败。 */
function assetsGrantErrorToResult(err: unknown): AdminWriteResult {
  const classified = err as Partial<{ kind: string; message: string }>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** mail 分类错误归一为写操作失败结果；不伪造成功回执。 */
function mailWriteFailure(err: unknown): AdminWriteResult {
  const classified = err as Partial<MailError>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** identity 目录行 → AdminRow；列键与注册表声明一一对应。 */
function userToRow(item: {
  userId: string
  username: string
  email: string
  displayName: string
  role: string
  status: string
  userGroup: string
  isPromoter: boolean
  lastLoginAt?: string
  createdAt: string
}): AdminRow {
  return {
    id: item.userId,
    name: item.displayName || item.username,
    role: item.role,
    status: item.status,
    group: item.userGroup,
    email: item.email,
    time: item.lastLoginAt || item.createdAt,
    isPromoter: item.isPromoter === true,
  }
}

/** 分组目录行 → AdminRow；列键与注册表声明一一对应；写表单预填字段随行携带。 */
function groupToRow(group: UserGroup): AdminRow {
  return {
    id: group.id,
    name: group.name,
    code: group.code,
    description: group.description,
    badgeLabel: group.badgeLabel,
    badgeStyle: group.badgeStyle,
    sortOrder: group.sortOrder,
    rate: group.ratioBasisPoints,
    ratioBasisPoints: group.ratioBasisPoints,
    pointsPerUsd: group.pointsPerUsd,
    pointsPerCny: group.pointsPerCny,
    allChannels: group.allChannels,
    modelOverrides: group.modelOverrides.map((override) => ({ ...override })),
    channelIds: group.channelIds,
    isDefault: group.isDefault,
    overrideCount: group.overrideCount,
    userCount: group.userCount,
  }
}

/**
 * logicalmodel 后台详情 wire → admin 域编辑视图。
 * 仅做 snake_case→camelCase 形状搬运：必填的模型字段（排序 / 单价五项 / active revision）
 * 直取不兜底；wire omitempty 的文本字段（icon / description / pricePolicy / billingMode /
 * 可用性错误）与缺集合按空串 / 空数组归一。可用性投影字段原样透传。
 */
function jsonObjectOrNull(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null
}

function logicalDetailFromDto(dto: AdminLogicalModelDetailDTO): LogicalModelDetailView {
  return {
    model: {
      id: dto.model.id,
      code: dto.model.code,
      name: dto.model.name,
      icon: dto.model.icon ?? '',
      description: dto.model.description ?? '',
      capability: dto.model.capability,
      enabled: dto.model.enabled,
      sortOrder: dto.model.sort_order,
      pricePolicy: dto.model.price_policy ?? '',
      billingMode: dto.model.billing_mode ?? '',
      unitPriceMicrocredits: dto.model.unit_price_microcredits,
      inputTokenPriceMicrocredits: dto.model.input_token_price_microcredits,
      outputTokenPriceMicrocredits: dto.model.output_token_price_microcredits,
      cachedTokenPriceMicrocredits: dto.model.cached_token_price_microcredits,
      cacheWriteTokenPriceMicrocredits: dto.model.cache_write_token_price_microcredits,
      revisionSequence: dto.model.revision_sequence,
      activeRevisionId: dto.model.active_revision_id,
      updatedAt: dto.model.updated_at,
    },
    revision:
      dto.revision === undefined
        ? undefined
        : {
            id: dto.revision.id,
            version: dto.revision.version,
            capabilitySpec: dto.revision.capability_spec,
            defaultOptions: dto.revision.default_options,
          },
    routeAvailable: dto.route_available,
    routeError: dto.route_error ?? '',
    capabilitySourceError: dto.capability_source_error ?? '',
    routes: (dto.routes ?? []).map((route) => ({
      id: route.route_id,
      revisionId: dto.revision?.id ?? '',
      channelModelId: route.channel_model_id,
      channelId: route.channel_id,
      enabled: route.enabled,
      priority: route.priority,
      weight: route.weight,
      channelEnabled: route.channel_enabled,
      channelModelEnabled: route.channel_model_enabled,
      capabilityConflict: route.capability_conflict,
      reason: route.reason ?? '',
    })),
    priceSkus: (dto.price_skus ?? []).map((sku) => ({
      id: sku.id,
      code: sku.code,
      name: sku.name,
      selectorKey: sku.selector_key,
      selector: sku.selector,
      billingMode: sku.billing_mode,
      unitPrice: sku.unit_price_microcredits,
      inputPrice: sku.input_token_price_microcredits,
      outputPrice: sku.output_token_price_microcredits,
      cachedPrice: sku.cached_token_price_microcredits,
      priority: sku.priority,
      enabled: sku.enabled,
    })),
  }
}

/** 台账条目 → AdminRow；登录方式 / 结果取自 metadata。投影字段均为条目已有字符串，空串原样保留。 */
function auditToRow(entry: AuditEntry): AdminRow {
  return {
    id: entry.id,
    user: entry.actorUserId || entry.summary,
    status: entry.result,
    device: entry.method,
    kind: entry.action,
    time: entry.createdAt,
    reason: entry.reason,
    ip: entry.ip,
    userAgent: entry.userAgent,
    sessionRef: entry.sessionRef,
    requestId: entry.requestId,
    traceId: entry.traceId,
    snapshotUsername: entry.snapshotUsername,
    snapshotDisplayName: entry.snapshotDisplayName,
    snapshotAccount: entry.snapshotAccount,
  }
}

const DEFAULT_PAGE_SIZE = 20

function skillSummaryToAdmin(item: {
  id: string
  slug: string
  ownerUserId: string
  scope: AdminSkillSummary['scope']
  name: string
  summary: string
  status: AdminSkillStatus
  tags: string[]
  iconResourceId: string
  categoryId: string
  currentVersionId: string
  versionLabel: string
  fileCount: number
  totalBytes: number
  revision: number
  createdAt: string
  updatedAt: string
}): AdminSkillSummary {
  return {
    id: item.id,
    slug: item.slug,
    ownerUserId: item.ownerUserId,
    scope: item.scope,
    name: item.name,
    summary: item.summary,
    status: item.status,
    tags: [...item.tags],
    iconResourceId: item.iconResourceId,
    categoryId: item.categoryId,
    currentVersionId: item.currentVersionId,
    versionLabel: item.versionLabel,
    fileCount: item.fileCount,
    totalBytes: item.totalBytes,
    revision: item.revision,
    createdAt: item.createdAt,
    updatedAt: item.updatedAt,
  }
}

function skillDetailToAdmin(item: Parameters<typeof skillSummaryToAdmin>[0] & {
  versions: AdminSkillDetail['versions']
  files: AdminSkillDetail['files']
}): AdminSkillDetail {
  return {
    ...skillSummaryToAdmin(item),
    versions: item.versions.map((v) => ({ ...v })),
    files: item.files.map((f) => ({ ...f })),
  }
}

function skillFilesToAdmin(res: AdminSkillFilesResult): AdminSkillFilesResult {
  return {
    skillId: res.skillId,
    versionId: res.versionId,
    versionLabel: res.versionLabel,
    revision: res.revision,
    fileCount: res.fileCount,
    totalBytes: res.totalBytes,
    files: res.files.map((f) => ({ ...f })),
  }
}

function curationToAdmin(snap: AdminSkillCurationSnapshot): AdminSkillCurationSnapshot {
  return {
    revision: snap.revision,
    roots: snap.roots.map((r) => ({ ...r })),
    categories: snap.categories.map((c) => ({ ...c })),
    assignments: snap.assignments.map((a) => ({ ...a })),
    updatedBy: snap.updatedBy,
    updatedAt: snap.updatedAt,
  }
}

function defaultsToAdmin(snap: AdminAgentSkillDefaultsSnapshot): AdminAgentSkillDefaultsSnapshot {
  return {
    scope: snap.scope,
    revision: snap.revision,
    items: snap.items.map((item) => ({ ...item })),
    totalBytes: snap.totalBytes,
    estimatedTokens: snap.estimatedTokens,
    danglingCount: snap.danglingCount,
    updatedBy: snap.updatedBy,
    updatedAt: snap.updatedAt,
  }
}

function classifiedFailure(err: unknown): AdminFailure {
  const classified = err as Partial<{ kind: string; message: string }>
  return {
    kind: typeof classified.kind === 'string' ? (classified.kind as AdminFailure['kind']) : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** 能力包分类化错误归一为域动作结果；不吞成假成功。 */
function classifiedAction(err: unknown): AdminActionResult {
  const classified = err as Partial<{ kind: string; message: string }>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/**
 * 系统性能完整快照读取失败 → 分类回执（保留 wire code 供页面说明哪条上游不可用）。
 * 不返回零值快照：503 是「某项后端不可用」的事实，不是健康。
 */
function performanceFailure(err: unknown): AdminPerformanceSnapshotResult {
  const classified = err as Partial<{ kind: string; message: string; code: string }>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
    code: typeof classified.code === 'string' ? classified.code : '',
  }
}

/** 反馈处置失败 → 分类回执；不伪造更新后的行。 */
function feedbackHandleFailure(err: unknown): AdminFeedbackHandleResult {
  const classified = err as Partial<{ kind: string; message: string }>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** 赠送策略写轴失败 → 分类回执；CAS 冲突（409 / conflict code）归一为 conflict，其余原样上报。 */
function affiliateWriteFailure(err: unknown): AdminWriteResult {
  const classified = err as Partial<{ kind: string; message: string; code: string; status: number }>
  const kind = typeof classified.kind === 'string' && classified.kind !== '' ? classified.kind : 'unknown'
  const code = typeof classified.code === 'string' ? classified.code : ''
  const resolved =
    kind === 'unknown' && (classified.status === 409 || code.includes('conflict')) ? 'conflict' : kind
  return { ok: false, kind: resolved, message: typeof classified.message === 'string' ? classified.message : '' }
}

/** 详情 wire → 域投影；绑定提供方 / 用户名 / 头像透传，不补默认值。 */
function detailFromWire(wire: AdminUserDetailWire): AdminUserDetailView {
  const identities = (wire.identities ?? []).map((binding) => ({
    provider: binding.provider,
    subject: binding.subject,
    providerUsername: binding.provider_username ?? '',
    avatarUrl: binding.avatar_url ?? '',
  }))
  return {
    userId: wire.user_id,
    username: wire.username,
    email: wire.email,
    displayName: wire.display_name,
    role: wire.role,
    status: wire.status,
    userGroup: wire.user_group,
    isPromoter: wire.is_promoter,
    emailVerified: wire.email_verified,
    phone: wire.phone,
    createdAt: wire.created_at,
    lastLoginAt: wire.last_login_at ?? '',
    provider: identities[0]?.provider ?? '',
    identities,
  }
}

/** 域筛选查询 → 能力包筛选；空值 / 空串省略不下发（不含分页）。 */
function toCallLogFilters(query: AnalyticsLogQuery): CallLogQuery {
  const empty = (value: string | null | undefined) =>
    value === null || value === undefined || value.trim() === '' ? undefined : value.trim()
  const rawOperation = empty(query.operation)
  const operation: CallLogOperation | undefined =
    rawOperation !== undefined &&
    (CALL_LOG_OPERATIONS as readonly string[]).includes(rawOperation)
      ? (rawOperation as CallLogOperation)
      : undefined
  return {
    status: empty(query.status),
    model: empty(query.model),
    user_id: empty(query.user),
    channel_id: empty(query.channel),
    capability: empty(query.capability),
    keyword: empty(query.keyword),
    operation,
    from: query.from ?? undefined,
    to: query.to ?? undefined,
  }
}

/** 域筛选查询 → 能力包分页查询；空值省略不下发。 */
function toCallLogQuery(query: AnalyticsLogQuery): CallLogQuery {
  return {
    ...toCallLogFilters(query),
    page: query.page,
    page_size: query.pageSize,
  }
}

/** 域恢复草稿 → 能力包 wire 请求；`waive` 不下发金额，幂等键缺省省略。 */
function recoveryRequestFromDraft(draft: CallLogRecoveryDraft): CallLogMediaRecoveryRequestDTO {
  const body: CallLogMediaRecoveryRequestDTO = {
    decision: draft.decision,
    reason: draft.reason,
  }
  if (draft.decision === 'restore_charge') body.amount_microcredits = draft.amountMicrocredits
  if (draft.idempotencyKey !== undefined && draft.idempotencyKey !== '') {
    body.idempotency_key = draft.idempotencyKey
  }
  return body
}

/** URL 转存草稿 → 能力包 wire 请求；`waive` 不下发金额，可选字段缺省省略。 */
function urlRecoveryRequestFromDraft(draft: CallLogUrlRecoveryDraft): CallLogUrlRecoveryRequestDTO {
  const body: CallLogUrlRecoveryRequestDTO = {
    url: draft.url,
    decision: draft.decision,
    reason: draft.reason,
  }
  if (draft.providerRequestId !== undefined && draft.providerRequestId !== '') {
    body.provider_request_id = draft.providerRequestId
  }
  if (draft.decision === 'restore_charge') body.amount_microcredits = draft.amountMicrocredits
  if (draft.idempotencyKey !== undefined && draft.idempotencyKey !== '') {
    body.idempotency_key = draft.idempotencyKey
  }
  return body
}

/** 能力包回执 wire → 域投影；错误码原样保留，成功时缺省。 */
function receiptFromWire(item: CallLogMediaRecoveryReceiptDTO): CallLogRecoveryReceipt {
  const result = item.result
  const receipt: CallLogRecoveryReceipt = {
    logId: item.log_id,
    taskId: item.task_id ?? result?.task_id,
    orderId: result?.order_id,
    status: result?.status ?? '',
    replayed: result?.replayed ?? false,
  }
  if (item.error !== undefined) receipt.error = item.error
  return receipt
}

/** query-task 草稿 → 能力包 wire 输入；可选字段缺省省略，决策字段仅退款订单携带。 */
function queryUpstreamInputFromDraft(draft: CallLogUpstreamTaskDraft): CallLogQueryUpstreamInputDTO {
  const body: CallLogQueryUpstreamInputDTO = {}
  if (draft.providerRequestId !== undefined && draft.providerRequestId !== '') {
    body.provider_request_id = draft.providerRequestId
  }
  if (draft.decision !== undefined) {
    body.decision = draft.decision
    if (draft.decision === 'restore_charge') {
      body.amount_microcredits = draft.amountMicrocredits
    }
  }
  if (draft.reason !== undefined && draft.reason !== '') body.reason = draft.reason
  if (draft.idempotencyKey !== undefined && draft.idempotencyKey !== '') {
    body.idempotency_key = draft.idempotencyKey
  }
  return body
}

/** query-task 结果 wire → 域投影；缺失字段保留缺省，不伪造状态。 */
function upstreamTaskFromWire(wire: CallLogQueryUpstreamResultDTO): CallLogUpstreamTask {
  const task: CallLogUpstreamTask = {
    taskId: wire.task_id,
    orderId: wire.order_id,
    providerRequestId: wire.provider_request_id,
    status: wire.status,
    providerStatus: wire.provider_status,
    recovered: wire.recovered,
    replayed: wire.replayed,
  }
  if (wire.resource !== undefined) {
    task.resource = {
      id: wire.resource.id,
      kind: wire.resource.kind,
      role: wire.resource.role ?? '',
      name: wire.resource.name ?? '',
    }
  }
  return task
}

/**
 * 查询失败错误 → 分类原因。优先按 HTTP `status` 判别（404 时 kind 可能落 'route'，不可信）；
 * 未携带状态 / 未知状态归 unknown，不解析 message 做分支。
 */
function queryTaskReasonFromError(err: unknown): CallLogUpstreamTaskFailureReason {
  const status = (err as { status?: number } | null)?.status
  switch (status) {
    case 400:
      return 'invalid'
    case 403:
      return 'forbidden'
    case 404:
      return 'not_found'
    case 409:
      return 'conflict'
    case 503:
      return 'unavailable'
    default:
      return 'unknown'
  }
}

/** query-task 批量回执 wire → 域投影；`result` 与 `error` 恰有其一。 */
function upstreamReceiptFromWire(item: CallLogQueryUpstreamReceiptDTO): CallLogUpstreamTaskReceipt {
  const receipt: CallLogUpstreamTaskReceipt = {
    logId: item.log_id,
    taskId: item.task_id ?? item.result?.task_id,
  }
  if (item.result !== undefined) receipt.task = upstreamTaskFromWire(item.result)
  if (item.error !== undefined) receipt.error = item.error
  return receipt
}

/** 导出单次最多读取的行数（对齐后端 `callLogMaxPageSize`；筛选透传、不受当前页码限制）。 */
const CALL_LOG_EXPORT_LIMIT = 200

/**
 * 登录日志默认覆盖的审计 action（与 identity `recordEvent` 写线逐字一致）：
 * 登录成功 / 失败、OAuth 登录（含 OAuth 注册）、登出、账号注册。
 * 管理面其它治理动作（如 user_group.* / logical_model.*）不进登录日志。
 */
const LOGIN_AUDIT_ACTIONS = [
  'identity.login_success',
  'identity.login_failure',
  'identity.oauth_login',
  'identity.logout',
  'identity.register',
] as const

/** 审计单次查询上限（与后端 `audit.api.MaxPageLimit` 一致）。 */
const AUDIT_PAGE_LIMIT = 100

interface AuditFilterBase {
  actorUserId?: string
  result?: string
  ip?: string
  method?: string
  keyword?: string
  from?: string
  to?: string
}

/**
 * 汇总多个 action 的登录事件并做真实分页：每个 action 单独读足前 `page * pageSize` 条
 * （审计端口每次最多 100 条，必要时按 offset 续读），合并按时间倒序切片。
 * 总数取各 action `total` 之和（同一过滤条件下的真实并集计数），不拿本页条数冒充总数。
 */
async function listMergedLoginLogs(
  audit: Pick<AuditLogPort, 'list'>,
  actions: readonly string[],
  filter: AuditFilterBase,
  page: number,
  pageSize: number,
): Promise<AdminListPage<AdminRow>> {
  const needed = page * pageSize
  const perAction = await Promise.all(
    actions.map(async (action) => {
      const entries: AuditEntry[] = []
      let total = 0
      let offset = 0
      while (offset < needed) {
        const limit = Math.min(AUDIT_PAGE_LIMIT, needed - offset)
        const result = await audit.list({ ...filter, action, limit, offset })
        total = result.total
        entries.push(...result.entries)
        if (result.entries.length < limit || entries.length >= total) break
        offset += limit
      }
      return { entries, total }
    }),
  )
  const total = perAction.reduce((sum, item) => sum + item.total, 0)
  const merged = perAction.flatMap((item) => item.entries)
  merged.sort((left, right) => {
    const byTime = Date.parse(right.createdAt) - Date.parse(left.createdAt)
    if (Number.isFinite(byTime) && byTime !== 0) return byTime
    return right.id < left.id ? -1 : right.id > left.id ? 1 : 0
  })
  return {
    rows: merged.slice((page - 1) * pageSize, needed).map(auditToRow),
    total,
    page,
  }
}

/** 后端调用日志记录 → AdminRow；列键与注册表声明一一对应。 */
function callLogToRow(record: CallLogRecord): AdminRow {
  return {
    id: record.id,
    time: record.created_at,
    model: record.model ?? '',
    modelCode: record.model_code ?? '',
    modelName: record.model_name ?? '',
    user: record.user_id ?? '',
    userDisplayName: record.user_display_name ?? '',
    channel: record.channel_id ?? '',
    channelName: record.channel_name ?? '',
    capability: record.capability ?? '',
    protocol: record.protocol ?? '',
    status: record.status,
    kind: record.operation ?? '',
    httpStatus: record.http_status,
    latencyMs: record.latency_ms,
    taskId: record.task_id ?? '',
    traceId: record.trace_id ?? '',
    requestId: record.request_id ?? '',
    providerRequestId: record.provider_request_id ?? '',
    method: record.method ?? '',
    endpointPath: record.endpoint_path ?? '',
    errorSummary: record.error_summary ?? '',
    mediaResourceId: record.media_resource_id ?? '',
    mediaKind: record.media_kind ?? '',
    mediaName: record.media_name ?? '',
    billingOrderId: record.billing_order_id ?? '',
    reservedMicrocredits: record.reserved_microcredits ?? null,
    actualMicrocredits: record.actual_microcredits ?? null,
    costMicrocredits: record.cost_microcredits ?? null,
    billingStatus: record.billing_status ?? null,
    usageAvailable: record.usage_available ?? null,
    inputTokens: record.input_tokens ?? null,
    outputTokens: record.output_tokens ?? null,
    cachedTokens: record.cached_tokens ?? null,
    cacheWriteTokens: record.cache_write_tokens ?? null,
    taskStatus: record.task_status ?? null,
    mediaStage: record.media_stage ?? null,
    providerStatus: record.provider_status ?? null,
    pollCount: record.poll_count ?? null,
    upstreamBaseUrl: record.upstream_base_url ?? '',
  }
}

/** 分析聚合 wire → 域投影；空集合归一为 `[]`，不伪造指标。 */
function analyticsKpiFromWire(kpi: CallLogAnalyticsKpi): AnalyticsKpi {
  return {
    total: kpi.total,
    succeeded: kpi.succeeded,
    failed: kpi.failed,
    successRate: kpi.success_rate ?? null,
    avgLatencyMs: kpi.avg_latency_ms,
    p95LatencyMs: kpi.p95_latency_ms,
    uniqueUsers: kpi.unique_users,
  }
}

function analyticsTrendFromWire(row: CallLogAnalyticsTrendPoint): AnalyticsTrendPoint {
  return {
    day: row.day,
    requests: row.requests,
    succeeded: row.succeeded,
    failed: row.failed,
    successRate: row.success_rate,
    avgLatencyMs: row.avg_latency_ms,
  }
}

function analyticsModelFromWire(row: CallLogAnalyticsModelStat): AnalyticsModelStat {
  return {
    model: row.model,
    capability: row.capability,
    requests: row.requests,
    succeeded: row.succeeded,
    failed: row.failed,
    successRate: row.success_rate,
    uniqueUsers: row.unique_users,
    avgLatencyMs: row.avg_latency_ms,
    p50LatencyMs: row.p50_latency_ms,
    p95LatencyMs: row.p95_latency_ms,
  }
}

function analyticsUserFromWire(row: CallLogAnalyticsUserStat): AnalyticsUserStat {
  return {
    userId: row.user_id,
    requests: row.requests,
    succeeded: row.succeeded,
    failed: row.failed,
    successRate: row.success_rate,
    lastSeenAt: row.last_seen_at,
    topModels: row.top_models ?? [],
    userDisplayName: row.user_display_name ?? '',
  }
}

function analyticsFailureFromWire(row: CallLogAnalyticsFailureStat): AnalyticsFailureStat {
  return {
    model: row.model,
    capability: row.capability,
    errorSummary: row.error_summary,
    errorType: row.error_type,
    count: row.count,
    lastSeenAt: row.last_seen_at,
  }
}

function analyticsOverviewFromWire(wire: CallLogAnalytics): AnalyticsOverview {
  return {
    from: wire.from,
    to: wire.to,
    kpi: analyticsKpiFromWire(wire.kpi),
    trend: (wire.trend ?? []).map(analyticsTrendFromWire),
    models: (wire.models ?? []).map(analyticsModelFromWire),
    users: (wire.users ?? []).map(analyticsUserFromWire),
    failures: (wire.failures ?? []).map(analyticsFailureFromWire),
  }
}

/** 服务商目录 wire → admin 域投影；只做 snake_case→camelCase 搬运，不重算标签 / 价格。 */
function providerCatalogViewFromDto(wire: ProviderCatalogViewDTO): ProviderCatalogView {
  return {
    source: wire.source,
    notice: wire.notice ?? '',
    updatedAt: wire.updated_at ?? '',
    fetchedAt: wire.fetched_at ?? '',
    tags: (wire.tags ?? []).map((tag) => ({
      id: tag.id,
      label: tag.label,
      tone: tag.tone,
    })),
    providers: (wire.providers ?? []).map((provider) => ({
      id: provider.id,
      name: provider.name,
      tags: provider.tags ?? [],
      logo: provider.logo ?? '',
      summary: provider.summary ?? '',
      website: provider.website ?? '',
      startsAt: provider.starts_at ?? '',
      endsAt: provider.ends_at ?? '',
      permanent: provider.permanent === true,
      baseUrl: provider.base_url ?? '',
      keyGuide: {
        url: provider.key_guide?.url ?? '',
        steps: provider.key_guide?.steps ?? [],
        keyPattern: provider.key_guide?.key_pattern ?? '',
        promo: provider.key_guide?.promo ?? '',
      },
      models: (provider.models ?? []).map((model) => ({
        modelKey: model.model_key,
        providerModelKey: model.provider_model_key,
        displayName: model.display_name,
        capability: model.capability,
        protocol: model.protocol,
        description: model.description ?? '',
        icon: model.icon ?? '',
        supported: model.supported === true,
        unsupportedReason: model.unsupported_reason ?? '',
        priceTiers: (model.price_tiers ?? []).map((tier) => ({
          selector: tier.selector,
          billingMode: tier.billing_mode,
          costUnitMicrocredits: tier.cost_unit_microcredits,
          costInputMicrocredits: tier.cost_input_microcredits,
          costOutputMicrocredits: tier.cost_output_microcredits,
          costCachedMicrocredits: tier.cost_cached_microcredits,
          costCacheWriteMicrocredits: tier.cost_cache_write_microcredits,
        })),
      })),
      installedCount: provider.installed_count,
    })),
  }
}

function providerCatalogVerifyFromDto(wire: ProviderCatalogVerifyResultDTO): ProviderCatalogVerifyResult {
  return {
    upstreamModelCount: wire.upstream_model_count,
    availableModels: wire.available_models ?? [],
    missingModels: wire.missing_models ?? [],
  }
}

function providerCatalogInstallReceiptFromDto(wire: ProviderCatalogInstallResultDTO): ProviderCatalogInstallReceipt {
  return {
    channelId: wire.channel_id,
    channelName: wire.channel_name,
    installedModelCount: wire.installed_model_count,
  }
}

/** admin 域安装草稿 → wire snake_case 载荷；适配器不替调用方重算加价或启用状态。 */
function providerCatalogInstallDraftToWire(
  draft: ProviderCatalogInstallDraft,
): ProviderCatalogInstallInputDTO {
  return {
    name: draft.name.trim(),
    api_key: draft.apiKey.trim(),
    markup_percent: draft.markupPercent,
    models: draft.models.map((model) => ({
      model_key: model.modelKey,
      markup_percent: model.markupPercent,
    })),
    enabled: draft.enabled,
  }
}

/** 能力包分类化失败 → admin 域失败回执；不解析 message，不吞成假成功。 */
function providerCatalogFailureFromError(err: unknown): ProviderCatalogFailure {
  const e = err as Partial<ProviderCatalogError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? (e.kind as ProviderCatalogFailureKind) : 'unknown',
    status: typeof e.status === 'number' ? e.status : 0,
    code: typeof e.code === 'string' ? e.code : '',
    message: typeof e.message === 'string' ? e.message : '',
  }
}

/** 活跃指标单周期 wire → 域视图；rateBps 原样透传 null，不换算、不造 0%。 */
function activityPeriodFromWire(wire: IdentityActivityPeriodWire): AdminActivityPeriod {
  return {
    current: wire.current,
    previous: wire.previous,
    delta: wire.delta,
    rateBps: wire.rate_bps,
  }
}

/** 概览活跃指标 wire → 域视图（snake_case → camelCase；字段名以后端 wire 为准）。 */
function activityMetricsFromWire(wire: IdentityActivityMetricsWire): AdminActivityMetrics {
  return {
    asOf: wire.as_of,
    scope: wire.scope,
    windowDays: wire.window_days,
    dau: activityPeriodFromWire(wire.dau),
    wau: activityPeriodFromWire(wire.wau),
    mau: activityPeriodFromWire(wire.mau),
    trend: (wire.trend ?? []).map((day: IdentityActivityTrendDayWire) => ({
      day: day.day,
      activeUsers: day.active_users,
      logins: day.logins,
    })),
  }
}

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort & Partial<PlatformStorageAdminPort>,
  /**
   * identity 管理目录轴；同一适配器还承载 identity.policy 策略管理轴（`IdentityPolicyAdminPort`）：
   * 策略方法按需探测（`typeof ... === 'function'`），未实现时沿用 fallback 的诚实不可用回退。
   */
  identityAdmin: Pick<
    AdminDirectoryPort,
    | 'listUsers'
    | 'getUserDetail'
    | 'createUser'
    | 'updateUser'
    | 'disableUser'
    | 'bulkDisableUsers'
  > &
    Partial<IdentityPolicyAdminPort> &
    Partial<IdentityActivityAdminPort>,
  audit: Pick<AuditLogPort, 'list'>,
  groups: GroupDirectoryAdminPort &
    Pick<LogicalModelAdminPort, 'listModels'> &
    LogicalModelAdminWritePort &
    LogicalModelAdminDetailPort &
    LogicalModelSimulationPort,
  /**
   * assets 管理面；同一适配器还承载 assets.policy 策略管理轴（`AssetsPolicyAdminPort`）：
   * 策略方法按需探测（`typeof ... === 'function'`），未实现时沿用 fallback 的诚实不可用回退。
   */
  assetsAdmin: AssetAdminPort & Partial<AssetsPolicyAdminPort>,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  mail: Pick<MailAdminPort, 'getConfig' | 'saveConfig' | 'sendTestEmail' | 'listLogs'>,
  channelAdmin: ChannelAdminPort &
    Partial<ChannelAdminWorkspacePort> &
    Pick<
      CallLogAdminReadPort,
      'listLogs' | 'logDetail' | 'logStats' | 'logMedia' | 'logAnalytics' | 'exportLogsCsv'
    > &
    Partial<CallLogAdminRecoveryPort>,
  announcements: AnnouncementsAdminPort,
  workbench: Pick<WorkbenchAdapter, 'listAdminTools'>,
  protocol: ProtocolCatalogPort,
  fallback: AdminPorts,
  storageQuota?: StorageQuotaAdminReadPort & StorageQuotaAdminWritePort & StorageQuotaPolicyAdminPort,
  /**
   * 推广人读轴注入（独立可选参数，与既有 `affiliate` 佣金轴并列，不改动其它端口实现）。
   * 未注入 / 调用失败 / 403 时 getAdminPromoter / getAffiliateSettings 诚实返回 null。
   */
  affiliatePromoter?: AffiliateAdminPromoterPort &
    AffiliateSettingsPort &
    AffiliateAdminPolicyPort,
  /**
   * 管理端账户余额批量读轴（billing capability）。由主 agent 在 `route-modules.ts`
   * 注入 `billingRuntime.appBillingAdapter`；未注入 / 失败 / 403 时
   * `getUserCreditAccounts` 返回 []，不伪造余额。
   */
  billingAccounts?: BillingAdminAccountsPort,
  /**
   * 管理端跨用户任务读轴（task capability）。由主 agent 在 `route-modules.ts`
   * 注入 `taskCapability.createTaskAdapter(runtime)` 的返回；未注入 / 失败 / 403
   * 时 `getUserTasks` 返回 null。
   *
   * 同一适配器还承载 task.policy 策略管理轴（`TaskPolicyAdminPort`）：策略方法按需探测
   * （`typeof ... === 'function'`），未实现时沿用 fallback 的诚实不可用回退。
   */
  taskAdmin?: TaskAdminReadPort & Partial<TaskPolicyAdminPort>,
  /**
   * billing 写轴透传：由主 agent 注入 `createBillingAdminPorts(...)` 返回的
   * `billingPorts`（已含真实 `grantCredits` 与兑换码批次 / 单码停用）；未注入时保留 fallback 的诚实不可用实现。
   */
  billingCreditWrite?: Partial<
    Pick<AdminPorts, 'getCreditPolicy' | 'saveCreditPolicy' | 'resetCreditPolicy'>
  > &
    Pick<
    AdminPorts,
    'grantCredits' | 'disableRedemptionBatch' | 'disableRedemptionCode'
  >,
  /**
   * 成本/利润概览读轴透传：由主 agent 注入 `createBillingAdminPorts(...)` 返回的
   * `billingPorts`（已含域侧 wire→域投影）；未注入时保留 fallback 的诚实不可用实现。
   */
  billingMetrics?: Pick<AdminPorts, 'getOrderMetrics'>,
  /**
   * 管理端账本读轴（billing capability）。由主 agent 在 `route-modules.ts`
   * 注入 `billingRuntime.appBillingAdapter`；未注入 / 失败 / 403 时
   * `getUserLedger` 返回 null。
   */
  billingRead?: BillingAdminReadPort,
  /**
   * 系统默认模型轴（logicalmodel capability）。由主 agent 在 `route-modules.ts`
   * 注入 `logicalModelRuntime.appLogicalModelAdapter`；方法按需探测
   * （`typeof ... === 'function'`），未注入时沿用 fallback 的诚实不可用回退。
   */
  modelDefaults?: Partial<LogicalModelDefaultsAdminPort>,
  /**
   * 系统性能只读快照轴（observability capability）。由主 agent 在 `route-modules.ts`
   * 注入该能力包的真实适配器；方法按需探测（`typeof ... === 'function'`），
   * 未注入时沿用 fallback 的诚实不可用回退（快照分类失败、进程子集 null）。
   */
  observability?: Partial<ObservabilitySnapshotPort>,
  /**
   * 反馈处置轴（feedback capability 管理端面）。由主 agent 在 `route-modules.ts` 注入真实适配器；
   * 方法按需探测，未注入时读轴返回 null（不当作空收件箱）、写轴返回 unavailable。
   */
  feedbackAdmin?: Partial<FeedbackAdminPort>,
  /**
   * 服务商目录向导轴（providercatalog capability）。由主 agent 在 `route-modules.ts`
   * 注入 `provider-catalog-runtime` 的适配器；未注入时读 / 校验 / 安装均沿用 fallback
   * 的分类化 unavailable，不伪造目录或安装成功。
   */
  providerCatalog?: ProviderCatalogPort,
  skillsAdmin?: Pick<
    SkillsAdminPort,
    | 'listAdminSkills'
    | 'getAdminSkill'
    | 'updateAdminSkill'
    | 'updateAdminSkillStatus'
    | 'deleteAdminSkill'
    | 'readAdminSkillFiles'
    | 'saveAdminSkillFiles'
  > &
    Pick<
      SkillsAdminConfigPort,
      | 'getAdminCuration'
      | 'updateAdminCuration'
      | 'getAgentSkillDefaults'
      | 'updateAgentSkillDefaults'
    >,
): AdminPorts {
  // ── UserPorts 轴实现 ───────────────────────────────────────────
  const axisUser: UserPorts = {
    async listUsers(query?: AdminUserQuery): Promise<AdminListPage<AdminRow>> {
      const page = await identityAdmin.listUsers(query)
      return {
        rows: page.items.map((item) =>
          userToRow({
            userId: item.user_id,
            username: item.username,
            email: item.email,
            displayName: item.display_name,
            role: item.role,
            status: item.status,
            userGroup: item.user_group,
            isPromoter: item.is_promoter === true,
            lastLoginAt: item.last_login_at,
            createdAt: item.created_at,
          }),
        ),
        total: page.total,
        page: page.page,
      }
    },

    async getUserDetail(userId: string): Promise<AdminUserDetailView | UserUnavailable> {
      const wire = await identityAdmin.getUserDetail(userId)
      return detailFromWire(wire)
    },

    async createUser(req: AdminUserDraft): Promise<AdminActionResult> {
      try {
        await identityAdmin.createUser({
          username: req.username.trim(),
          email: req.email.trim(),
          phone: req.phone.trim(),
          password: req.password,
          display_name: req.displayName.trim(),
          role: req.role,
          status: req.status || undefined,
          user_group: req.userGroup.trim(),
          is_promoter: req.isPromoter,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async updateUser(userId: string, req: AdminUserUpdateDraft): Promise<AdminActionResult> {
      try {
        await identityAdmin.updateUser(userId, {
          display_name: req.displayName.trim(),
          role: req.role,
          status: req.status,
          user_group: req.userGroup.trim(),
          is_promoter: req.isPromoter,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async disableUser(userId: string): Promise<AdminActionResult> {
      try {
        await identityAdmin.disableUser(userId)
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async bulkDisableUsers(userIds: string[]): Promise<AdminBulkDisableResult> {
      const result = await identityAdmin.bulkDisableUsers(userIds)
      return { disabled: result.disabled, skipped: result.skipped }
    },

  }

  // ── UserGroupPorts 轴实现 ───────────────────────────────────────────
  const axisUserGroup: UserGroupPorts = {
    async listUserGroups(): Promise<AdminListPage<AdminRow>> {
      const list = await groups.listGroups()
      return { rows: list.map(groupToRow), total: list.length, page: 1 }
    },

    async createUserGroup(input: AdminUserGroupDraft): Promise<AdminActionResult> {
      try {
        await groups.createGroup({
          code: input.code,
          name: input.name,
          description: input.description,
          badgeLabel: input.badgeLabel,
          badgeStyle: input.badgeStyle,
          sortOrder: input.sortOrder,
          ratioBasisPoints: input.ratioBasisPoints,
          pointsPerUsd: input.pointsPerUsd,
          pointsPerCny: input.pointsPerCny,
          allChannels: input.allChannels,
          modelOverrides: input.modelOverrides,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async updateUserGroup(id: string, input: AdminUserGroupDraft): Promise<AdminActionResult> {
      try {
        await groups.updateGroup(id, {
          code: input.code,
          name: input.name,
          description: input.description,
          badgeLabel: input.badgeLabel,
          badgeStyle: input.badgeStyle,
          sortOrder: input.sortOrder,
          ratioBasisPoints: input.ratioBasisPoints,
          pointsPerUsd: input.pointsPerUsd,
          pointsPerCny: input.pointsPerCny,
          allChannels: input.allChannels,
          modelOverrides: input.modelOverrides,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async deleteUserGroup(id: string): Promise<AdminActionResult> {
      try {
        await groups.deleteGroup(id)
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async listUserGroupChannels(groupId: string): Promise<string[] | UserGroupUnavailable> {
      try {
        return await groups.listGroupChannels(groupId)
      } catch {
        // 读取失败不等于“没有授权”；返回 null，调用方据此不改写现有授权。
        return null
      }
    },

    async updateUserGroupChannels(groupId: string, channelIds: string[]): Promise<AdminActionResult> {
      try {
        await groups.replaceGroupChannels(groupId, channelIds)
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

  }

  // ── UserInspectionPorts 轴实现 ───────────────────────────────────────────
  const axisUserInspection: UserInspectionPorts = {
    async getUserCreditAccounts(userIds: string[]): Promise<AdminUserCreditAccountView[]> {
      if (!billingAccounts || userIds.length === 0) return []
      try {
        const accounts = await billingAccounts.adminAccounts(userIds)
        return userIds.flatMap((userId) => {
          const account = accounts[userId]
          if (!account) return []
          return [
            {
              userId,
              availableMicrocredits: toFiniteNumber(account.available_microcredits),
              reservedMicrocredits: toFiniteNumber(account.reserved_microcredits),
            },
          ]
        })
      } catch {
        return []
      }
    },

    async getUserLedger(
      userId: string,
      query?: { entryType?: string; page?: number; pageSize?: number },
    ): Promise<AdminUserLedgerPageView | UserInspectionUnavailable> {
      if (!billingRead) return null
      try {
        const page = await billingRead.adminLedger({
          user_id: userId,
          entry_type: query?.entryType,
          page: query?.page,
          page_size: query?.pageSize,
        })
        return {
          entries: (page.entries ?? []).map((entry) => ({
            id: entry.id ?? '',
            userId: entry.user_id ?? '',
            entryType: entry.entry_type ?? '',
            amountMicrocredits: toFiniteNumber(entry.amount_microcredits),
            availableAfterMicrocredits: toFiniteNumber(entry.available_after_microcredits),
            reservedAfterMicrocredits: toFiniteNumber(entry.reserved_after_microcredits),
            memo: entry.memo ?? '',
            createdAt: entry.created_at ?? '',
          })),
          total: toFiniteNumber(page.total),
          page: toFiniteNumber(page.page),
          pageSize: toFiniteNumber(page.page_size),
        }
      } catch {
        return null
      }
    },

    async getUserTasks(
      userId: string,
      query?: { status?: string; page?: number; pageSize?: number },
    ): Promise<AdminUserTaskPageView | UserInspectionUnavailable> {
      if (!taskAdmin) return null
      try {
        const page = await taskAdmin.adminUserTasks(userId, {
          status: query?.status,
          page: query?.page,
          page_size: query?.pageSize,
        })
        return {
          items: (page.items ?? []).map((item) => ({
            id: item.id ?? '',
            type: item.type ?? '',
            capability: item.capability ?? '',
            status: item.status ?? '',
            stage: item.stage ?? '',
            progress: toFiniteNumber(item.progress),
            model: item.model ?? '',
            error: item.error ?? '',
            createdAt: item.created_at ?? '',
            updatedAt: item.updated_at ?? '',
          })),
          total: toFiniteNumber(page.total),
          page: toFiniteNumber(page.page),
          pageSize: toFiniteNumber(page.page_size),
        }
      } catch {
        return null
      }
    },

    async getUserAuditEvents(
      userId: string,
      query?: { page?: number; pageSize?: number },
    ): Promise<AdminUserAuditPageView | UserInspectionUnavailable> {
      const pageSize = query?.pageSize ?? DEFAULT_PAGE_SIZE
      const page = Math.max(1, query?.page ?? 1)
      try {
        const result = await audit.list({
          targetType: 'identity_user',
          targetId: userId,
          limit: pageSize,
          offset: (page - 1) * pageSize,
        })
        return {
          entries: result.entries.map((entry) => ({
            id: entry.id ?? '',
            actorUserId: entry.actorUserId ?? '',
            action: entry.action ?? '',
            targetType: entry.targetType ?? '',
            targetId: entry.targetId ?? '',
            summary: entry.summary ?? '',
            reason: entry.reason ?? '',
            createdAt: entry.createdAt ?? '',
          })),
          total: toFiniteNumber(result.total),
        }
      } catch {
        return null
      }
    },

  }

  // ── AffiliatePorts 轴实现 ───────────────────────────────────────────
  const affiliatePolicy: AffiliateAdminPolicyPort | undefined = affiliatePromoter
  const axisAffiliate: AffiliatePorts = {
    async getAdminPromoter(userId: string): Promise<AdminPromoterView | AffiliateUnavailable> {
      if (!affiliatePromoter) return null
      try {
        const wire = await affiliatePromoter.adminPromoter(userId)
        return {
          code: wire.code,
          rateBps: toFiniteNumber(wire.rate_bps),
          enabled: wire.enabled,
          mode: wire.mode,
          referredCount: toFiniteNumber(wire.stats.referred_count),
          paidInviteeCount: toFiniteNumber(wire.stats.paid_invitee_count),
          commissionCount: toFiniteNumber(wire.stats.commission_count),
          totalCommissionMicrocredits: toFiniteNumber(wire.stats.total_commission_microcredits),
          rechargeAmountCents: toFiniteNumber(wire.stats.recharge_amount_cents),
        }
      } catch {
        return null
      }
    },

    async getAffiliateSettings(): Promise<AdminAffiliateSettingsView | AffiliateUnavailable> {
      if (!affiliatePromoter) return null
      try {
        const wire = await affiliatePromoter.settings()
        return {
          enabled: wire.enabled,
          mode: wire.mode,
          rateBps: toFiniteNumber(wire.rate_bps),
        }
      } catch {
        return null
      }
    },

    async listAffiliateCommissions(query?: AdminAffiliateCommissionQuery): Promise<AdminListPage<AdminRow>> {
      const result = await affiliate.commissions({
        page: query?.page,
        page_size: query?.pageSize,
      })
      const commissions = result.commissions ?? []
      const rows: AdminRow[] = commissions.map(commissionRecordToRow)
      return { rows, total: result.total, page: result.page }
    },

    async getAffiliateBonusPolicy(): Promise<AdminAffiliateBonusPolicySnapshot | AffiliateUnavailable> {
      if (!affiliatePolicy) return null
      try {
        const wire = await affiliatePolicy.getBonusPolicy()
        return bonusPolicyWireToSnapshot(wire)
      } catch {
        return null
      }
    },

    async saveAffiliateBonusPolicy(
      policy: AdminAffiliateBonusPolicy,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (!affiliatePolicy) return { ok: false, kind: 'unavailable', message: '' }
      try {
        const wire = await affiliatePolicy.saveBonusPolicy({
          policy: {
            signup_bonus_microcredits: policy.signupBonusMicrocredits,
            checkin_bonus_microcredits: policy.checkinBonusMicrocredits,
            revision: expectedRevision,
          },
          expected_revision: expectedRevision,
        })
        return { ok: true, key: 'affiliate-policy', revision: wire.revision ?? null }
      } catch (err) {
        return affiliateWriteFailure(err)
      }
    },

    async resetAffiliateBonusPolicy(expectedRevision: number): Promise<AdminWriteResult> {
      if (!affiliatePolicy) return { ok: false, kind: 'unavailable', message: '' }
      try {
        const wire = await affiliatePolicy.resetBonusPolicy(expectedRevision)
        return { ok: true, key: 'affiliate-policy', revision: wire.revision ?? null }
      } catch (err) {
        return affiliateWriteFailure(err)
      }
    },

  }

  // ── AuditPorts 轴实现 ───────────────────────────────────────────
  const axisAudit: AuditPorts = {
    async listLoginLogs(query?: AdminLoginLogQuery): Promise<AdminListPage<AdminRow>> {
      const pageSize = query?.pageSize ?? DEFAULT_PAGE_SIZE
      const page = Math.max(1, query?.page ?? 1)
      const filter: AuditFilterBase = {
        actorUserId: query?.actorUserId,
        result: query?.result,
        ip: query?.ip,
        method: query?.method,
        keyword: query?.keyword,
        from: query?.from,
        to: query?.to,
      }
      // 显式指定 action 时沿用单 action 端口能力（offset 分页，一次请求）。
      if (query?.action !== undefined && query.action.trim() !== '') {
        const action = query.action.trim()
        const result = await audit.list({
          ...filter,
          action,
          limit: pageSize,
          offset: (page - 1) * pageSize,
        })
        return {
          rows: result.entries.map(auditToRow),
          total: result.total,
          page,
        }
      }
      // 未指定 action：登录日志只显示登录相关事件；audit 端口只支持单 action，
      // 按 identity 写线实际 action 名称逐个查询并合并，默认不显示其余治理台账。
      return listMergedLoginLogs(audit, LOGIN_AUDIT_ACTIONS, filter, page, pageSize)
    },

  }

  // ── FeedbackAdminPorts 轴实现 ──────────────────────────────────────────
  const axisFeedback: FeedbackAdminPorts = {
    async listFeedbacks(query: AdminFeedbackQuery): Promise<AdminFeedbackPage | FeedbackUnavailable> {
      if (feedbackAdmin === undefined || typeof feedbackAdmin.pageFeedbacks !== 'function') {
        return fallback.listFeedbacks(query)
      }
      try {
        return await feedbackAdmin.pageFeedbacks({
          page: query.page,
          page_size: query.pageSize,
          status: query.status ?? '',
          kind: query.kind ?? '',
          q: query.keyword ?? '',
        })
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不把「读不到」当成空收件箱。
        return null
      }
    },

    async handleFeedback(
      id: string,
      draft: AdminFeedbackHandleDraft,
    ): Promise<AdminFeedbackHandleResult> {
      if (feedbackAdmin === undefined || typeof feedbackAdmin.handleFeedback !== 'function') {
        return fallback.handleFeedback(id, draft)
      }
      try {
        const row = await feedbackAdmin.handleFeedback(id, {
          status: draft.status,
          admin_note: draft.note,
          reply: draft.reply,
        })
        return { ok: true, row }
      } catch (err) {
        return feedbackHandleFailure(err)
      }
    },

    async deleteFeedback(id: string): Promise<AdminFeedbackHandleResult> {
      if (feedbackAdmin === undefined || typeof feedbackAdmin.deleteFeedback !== 'function') {
        return fallback.deleteFeedback?.(id) ?? { ok: false, kind: 'unavailable', message: '' }
      }
      try {
        await feedbackAdmin.deleteFeedback(id)
        return { ok: true }
      } catch (err) {
        return feedbackHandleFailure(err)
      }
    },

  }

  // ── SystemPerformancePorts 轴实现 ──────────────────────────────────────
  const axisSystemPerformance: SystemPerformancePorts = {
    async getSystemPerformance(): Promise<AdminPerformanceSnapshotResult> {
      if (observability === undefined || typeof observability.getSnapshot !== 'function') {
        return fallback.getSystemPerformance()
      }
      try {
        return { ok: true, snapshot: await observability.getSnapshot() }
      } catch (err) {
        // 503 / 403 分类回执原样上报（含 wire code），不返回零值快照冒充健康。
        return performanceFailure(err)
      }
    },

    async getSystemPerformanceProcess(): Promise<AdminProcessSnapshot | SystemPerformanceUnavailable> {
      if (
        observability === undefined ||
        typeof observability.getProcessSnapshot !== 'function'
      ) {
        return fallback.getSystemPerformanceProcess()
      }
      try {
        return await observability.getProcessSnapshot()
      } catch {
        // 进程子集也读不到：null（面板落不可用空态），不造进程指标。
        return null
      }
    },

  }

  // ── MailPorts 轴实现 ───────────────────────────────────────────
  const axisMail: MailPorts = {
    async getEmailConfig(): Promise<AdminRow | MailUnavailable> {
      const config = await mail.getConfig()
      if (config === null) return null
      return {
        enabled: config.enabled,
        host: config.host,
        port: config.port,
        username: config.username,
        encryption: config.encryption,
        fromEmail: config.fromEmail,
        fromName: config.fromName,
        hasPassword: config.hasPassword,
        updatedBy: config.updatedBy,
        revision: config.revision,
        createdAt: config.createdAt,
        updatedAt: config.updatedAt,
      }
    },

    async saveEmailConfig(draft: AdminRow): Promise<AdminWriteResult> {
      try {
        const saved = await mail.saveConfig({
          enabled: draft.enabled === true,
          host: String(draft.host ?? ''),
          port: toFiniteNumber(
            typeof draft.port === 'number' || typeof draft.port === 'string' ? draft.port : null,
          ),
          username: String(draft.username ?? ''),
          password: String(draft.password ?? ''),
          encryption: String(draft.encryption ?? ''),
          fromEmail: String(draft.fromEmail ?? ''),
          fromName: String(draft.fromName ?? ''),
        })
        return { ok: true, key: 'email', revision: saved.revision }
      } catch (err) {
        return mailWriteFailure(err)
      }
    },

    async sendTestEmail(recipient: string, signal?: AbortSignal): Promise<AdminWriteResult> {
      try {
        await mail.sendTestEmail(recipient, signal)
        // 测试信是无实体版本的动作：成功不携带存储版本，显式回执 null。
        return { ok: true, key: 'test', revision: null }
      } catch (err) {
        return mailWriteFailure(err)
      }
    },

    async listEmailLogs(query?: AdminEmailLogQuery): Promise<AdminListPage<AdminRow>> {
      const page = await mail.listLogs({
        keyword: query?.keyword ?? '',
        purpose: query?.purpose ?? '',
        status: query?.status ?? '',
        from: query?.from ?? '',
        to: query?.to ?? '',
        page: query?.page ?? 1,
        pageSize: query?.pageSize ?? DEFAULT_PAGE_SIZE,
      })
      const rows: AdminRow[] = page.logs.map((log) => ({
        id: log.id,
        recipient: log.toAddress,
        kind: log.purpose,
        status: log.status,
        subject: log.subject,
        reason: log.reason,
        time: log.createdAt,
        error: log.error,
        stage: log.stage,
        durationMs: log.durationMs,
        smtpHost: log.smtpHost,
      }))
      return { rows, total: page.total, page: page.page, pageSize: page.pageSize, stats: page.last24h }
    },

  }

  // ── ProviderPorts 轴实现 ───────────────────────────────────────────
  const axisProvider: ProviderPorts = {
    async listChannels(): Promise<AdminListPage<AdminRow>> {
      const items = await channelAdmin.listChannels()
      return { rows: items.map(channelToRow), total: items.length, page: 1 }
    },

    async listModels(): Promise<AdminListPage<AdminRow>> {
      const items = await channelAdmin.listChannelModels()
      return { rows: items.map(channelModelToRow), total: items.length, page: 1 }
    },

    async createChannel(input: ChannelWriteInput): Promise<AdminWriteResult> {
      try {
        const channel = await channelAdmin.createChannel(channelInputToDto(input))
        return { ok: true, key: channel.id, revision: channel.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async updateChannel(id: string, input: ChannelWriteInput): Promise<AdminWriteResult> {
      try {
        const channel = await channelAdmin.updateChannel(id, channelInputToDto(input))
        return { ok: true, key: channel.id, revision: channel.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async deleteChannel(id: string): Promise<AdminWriteResult> {
      try {
        await channelAdmin.deleteChannel(id)
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async createChannelModel(input: ChannelModelWriteInput): Promise<AdminWriteResult> {
      try {
        const model = await channelAdmin.createChannelModel(channelModelInputToDto(input))
        return { ok: true, key: model.channel_model_id, revision: model.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async updateChannelModel(id: string, input: ChannelModelWriteInput): Promise<AdminWriteResult> {
      try {
        const model = await channelAdmin.updateChannelModel(id, channelModelInputToDto(input))
        return { ok: true, key: model.channel_model_id, revision: model.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async deleteChannelModel(id: string): Promise<AdminWriteResult> {
      try {
        await channelAdmin.deleteChannelModel(id)
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async toggleChannelModel(id: string, enabled: boolean): Promise<AdminWriteResult> {
      try {
        const model = await channelAdmin.toggleChannelModel(id, enabled)
        return { ok: true, key: model.channel_model_id, revision: model.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async reorderChannels(ids: string[]): Promise<AdminWriteResult> {
      try {
        await channelAdmin.reorderChannels(ids)
        // 排序接口只回状态；写后回读列表取受影响行的真实 revision。
        const list = await channelAdmin.listChannels()
        const first = list.find((c) => ids.includes(c.id)) ?? list[0]
        return { ok: true, key: first?.id ?? '', revision: first?.revision ?? null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async reorderChannelModels(channelId: string, ids: string[]): Promise<AdminWriteResult> {
      try {
        await channelAdmin.reorderChannelModels(channelId, ids)
        const list = await channelAdmin.listChannelModels()
        const first =
          list.find((m) => ids.includes(m.channel_model_id)) ?? list[0]
        return { ok: true, key: first?.channel_model_id ?? '', revision: first?.revision ?? null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async exportChannelsConfig(ids?: string[]): Promise<Blob | ProviderUnavailable> {
      try {
        // ids 为空导出全部；传入单 id 导出单渠道（凭证无关信封）。
        const file: ChannelTransferFileDTO = await channelAdmin.exportChannels(ids)
        const text = JSON.stringify(file, null, 2)
        return new Blob([text], { type: 'application/json;charset=utf-8' })
      } catch {
        // 导出失败返回 null，不伪造配置文件。
        return null
      }
    },

    async importChannelsConfig(file: File): Promise<ChannelConfigImportResult> {
      let parsed: ChannelTransferFileDTO
      try {
        const text = await file.text()
        parsed = JSON.parse(text) as ChannelTransferFileDTO
      } catch (err) {
        // 文件内容不是合法 JSON：分类为 invalid，不抛裸异常。
        const message = err instanceof Error ? err.message : ''
        return { ok: false, kind: 'invalid', message }
      }
      try {
        const result: ChannelTransferResultDTO = await channelAdmin.importChannels(parsed)
        return {
          ok: true,
          created: result.created_channels,
          updated: result.updated_channels,
          savedModels: result.saved_models,
          savedTiers: result.saved_tiers,
          errors: result.errors,
        }
      } catch (err) {
        return configImportFailure(err)
      }
    },

    async duplicateChannel(id: string): Promise<AdminWriteResult> {
      if (!channelAdmin.duplicateChannel) return UNAVAILABLE_WRITE
      try {
        const channel = await channelAdmin.duplicateChannel(id)
        return { ok: true, key: channel.id, revision: channel.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async updateConcurrencyLimit(id: string, limit: number): Promise<AdminWriteResult> {
      if (!channelAdmin.updateConcurrencyLimit) return UNAVAILABLE_WRITE
      try {
        const channel = await channelAdmin.updateConcurrencyLimit(id, limit)
        return { ok: true, key: channel.id, revision: channel.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async toggleChannel(id: string, enabled: boolean): Promise<AdminWriteResult> {
      try {
        const list = await channelAdmin.listChannels()
        const current = list.find((item) => item.id === id)
        if (!current) return { ok: false, kind: 'not_found', message: '' }
        const record = channelFromRow(channelToRow(current))
        const input: ChannelWriteInput = {
          name: record.name,
          baseUrl: record.baseUrl,
          apiFormat: record.apiFormat,
          concurrencyLimit: record.concurrencyLimit,
          enabled,
          proxyUrl: record.proxyUrl,
          apiKey: '',
          secretKey: '',
        }
        const channel = await channelAdmin.updateChannel(id, channelInputToDto(input))
        return { ok: true, key: channel.id, revision: channel.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async listChannelModelsByChannel(channelId: string): Promise<AdminRow[]> {
      if (!channelAdmin.listChannelModelsByChannel) {
        const all = await channelAdmin.listChannelModels()
        return all.filter((item) => item.channel_id === channelId).map(channelModelToRow)
      }
      const items = await channelAdmin.listChannelModelsByChannel(channelId)
      return items.map(channelModelToRow)
    },

  }

  // ── PriceTierPorts / ModelBatchPorts 轴实现 ────────────────────────────
  const axisPriceTier: PriceTierPorts = {
    async listPriceTiers(channelModelId: string): Promise<AdminPriceTierRecord[]> {
      if (!channelAdmin.listPriceTiers) throw new Error('unavailable')
      const items = await channelAdmin.listPriceTiers(channelModelId)
      return items.map(priceTierToRecord)
    },
    async savePriceTier(tier: AdminPriceTierRecord): Promise<AdminActionResult> {
      if (!channelAdmin.savePriceTier) return UNAVAILABLE_ADMIN_ACTION
      try {
        await channelAdmin.savePriceTier(priceTierFromRecord(tier))
        return { ok: true }
      } catch (err) {
        return actionResultFromError(err)
      }
    },
    async deletePriceTier(id: string): Promise<AdminActionResult> {
      if (!channelAdmin.deletePriceTier) return UNAVAILABLE_ADMIN_ACTION
      try {
        await channelAdmin.deletePriceTier(id)
        return { ok: true }
      } catch (err) {
        return actionResultFromError(err)
      }
    },
  }

  const axisModelBatch: ModelBatchPorts = {
    async batchDeleteChannelModels(ids: string[]): Promise<AdminBatchResult> {
      if (!channelAdmin.batchDeleteChannelModels) return UNAVAILABLE_ADMIN_BATCH
      try {
        const result = await channelAdmin.batchDeleteChannelModels(ids)
        return { ok: true, updated: result.updated }
      } catch (err) {
        return batchResultFromError(err)
      }
    },
    async batchRepriceChannelModels(
      ids: string[],
      patch: AdminChannelPricePatch,
    ): Promise<AdminBatchResult> {
      if (!channelAdmin.batchRepriceChannelModels) return UNAVAILABLE_ADMIN_BATCH
      try {
        const result = await channelAdmin.batchRepriceChannelModels(ids, {
          unit_price_microcredits: patch.unitPriceMicrocredits,
          input_token_price_microcredits: patch.inputTokenPriceMicrocredits,
          output_token_price_microcredits: patch.outputTokenPriceMicrocredits,
        })
        return { ok: true, updated: result.updated }
      } catch (err) {
        return batchResultFromError(err)
      }
    },
    async batchUpdateChannelModelProtocol(ids: string[], protocol: string): Promise<AdminBatchResult> {
      if (!channelAdmin.batchUpdateChannelModelProtocol) return UNAVAILABLE_ADMIN_BATCH
      try {
        const result = await channelAdmin.batchUpdateChannelModelProtocol(ids, protocol)
        return { ok: true, updated: result.updated }
      } catch (err) {
        return batchResultFromError(err)
      }
    },
  }

  // ── ProviderProbePorts 轴实现 ───────────────────────────────────────────
  const axisProviderProbe: ProviderProbePorts = {
    async listChannelHealth(): Promise<AdminChannelHealth[] | ProviderProbeUnavailable> {
      try {
        const items = await channelAdmin.listChannelHealth()
        return items.map(channelHealthFromDto)
      } catch {
        // 健康读轴失败 / 未接通：返回 null，页面展示不可用，不造假健康数据。
        return null
      }
    },

    async listChannelModelHealth(channelId?: string): Promise<AdminChannelModelHealth[] | ProviderProbeUnavailable> {
      try {
        const items = await channelAdmin.listChannelModelHealth(channelId)
        return items.map(channelModelHealthFromDto)
      } catch {
        // 逐模型健康读轴失败 / 未接通：返回 null，页面展示不可用，不造假健康数据。
        return null
      }
    },

    async fetchUpstreamModels(channelId: string): Promise<UpstreamCandidateRow[] | ProviderProbeUnavailable> {
      try {
        const items = await channelAdmin.fetchUpstreamModels(channelId)
        return items.map(candidateToRow)
      } catch {
        return null
      }
    },

    async probeChannelModel(id: string): Promise<ProbeRow | ProviderProbeUnavailable> {
      try {
        const result = await channelAdmin.probeChannelModel(id)
        return { ok: result.ok, detail: result.detail }
      } catch (err) {
        const e = err as Partial<ChannelAdminError>
        // 未接通（503/unavailable）如实返回 null；其余失败保留原因，不造假成功。
        if (e.kind === 'unavailable') return null
        return { ok: false, detail: typeof e.message === 'string' ? e.message : '' }
      }
    },

    async importUpstreamModels(
      channelId: string,
      candidates: UpstreamCandidateRow[],
    ): Promise<AdminWriteResult> {
      try {
        const models = await channelAdmin.importUpstreamModels(channelId, candidates.map(rowToCandidate))
        const first = models[0]
        return { ok: true, key: first?.channel_model_id ?? '', revision: first?.revision ?? null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

  }

  // ── ModelCatalogPorts 轴实现 ───────────────────────────────────────────
  const axisModelCatalog: ModelCatalogPorts = {
    async listProtocols(query?: ProtocolListQuery): Promise<ProtocolMetadataDTO[]> {
      // DTO 与域只读形状一致：薄转发，不翻译、不伪造能力声明；失败原样抛出由 hook 降级。
      return protocol.listProtocols(query)
    },

    async listLogicalModels(): Promise<AdminListPage<AdminRow> | ModelCatalogUnavailable> {
      const items = await groups.listModels()
      // 列表行只做 wire 投影：规格载荷随 active revision 随行透传（capability_spec），
      // 不二次读详情、不按 id#revision 缓存、不做失败降级；协议来源不在本轴伪造。
      return {
        rows: items.map((m) => ({
          id: m.id,
          name: m.name,
          code: m.code,
          capability: m.capability,
          status: m.enabled ? 'enabled' : 'disabled',
          icon: m.icon ?? '',
          description: m.description ?? '',
          sortOrder: m.sort_order,
          pricePolicy: m.price_policy ?? '',
          billingMode: m.billing_mode ?? '',
          unitPriceMicrocredits: m.unit_price_microcredits,
          activeRevisionId: m.active_revision_id ?? '',
          capabilitySpec: jsonObjectOrNull(m.capability_spec),
          routeAvailable: m.route_available,
          routeError: m.route_error ?? '',
          capabilitySourceError: m.capability_source_error ?? '',
          routeViews: (m.routes ?? []).map((route) => ({
            routeId: route.route_id,
            channelModelId: route.channel_model_id,
            channelId: route.channel_id,
            enabled: route.enabled,
            priority: route.priority,
            weight: route.weight,
            channelEnabled: route.channel_enabled,
            channelModelEnabled: route.channel_model_enabled,
            capabilityConflict: route.capability_conflict,
            reason: route.reason ?? '',
          })),
          revision: m.revision_sequence,
          time: m.updated_at,
        })),
        total: items.length,
        page: 1,
      }
    },

    async createLogicalModel(input: LogicalModelDraft): Promise<AdminWriteResult> {
      try {
        // 草稿与能力包 input 同形，薄转发不重排字段；回执键取服务端返回实体 id。
        const created = await groups.createModel(input)
        return { ok: true, key: created.id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async updateLogicalModel(id: string, input: LogicalModelDraft): Promise<AdminWriteResult> {
      try {
        const updated = await groups.updateModel(id, input)
        return { ok: true, key: updated.id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async archiveLogicalModel(id: string): Promise<AdminWriteResult> {
      try {
        await groups.archiveModel(id)
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async publishLogicalRevision(
      modelId: string,
      input: LogicalRevisionDraft,
    ): Promise<AdminWriteResult> {
      try {
        const revision = await groups.publishRevision(modelId, input)
        return { ok: true, key: revision.id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async getLogicalModelDetail(id: string): Promise<LogicalModelDetailView | ModelCatalogUnavailable> {
      // 读轴失败原样抛出，由取数 hook 落 unavailable，不伪造空详情。
      const dto = await groups.getAdminModelDetail(id)
      return logicalDetailFromDto(dto)
    },

    async saveLogicalRoute(input: LogicalRouteDraft): Promise<AdminWriteResult> {
      try {
        const route = await groups.saveRoute(input)
        return { ok: true, key: route.id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async deleteLogicalRoute(id: string): Promise<AdminWriteResult> {
      try {
        await groups.deleteRoute(id)
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async saveLogicalPriceSKU(input: LogicalPriceSKUDraft): Promise<AdminWriteResult> {
      try {
        const sku = await groups.savePriceSKU(input)
        return { ok: true, key: sku.id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async deleteLogicalPriceSKU(id: string): Promise<AdminWriteResult> {
      try {
        await groups.deletePriceSKU(id)
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

  }

  // ── LogicalSimulationPorts 轴实现 ───────────────────────────────────
  const axisLogicalSimulation: LogicalSimulationPorts = {
    async simulateLogicalModel(modelId, intent): Promise<LogicalSimulationResult> {
      const wire = await groups.simulateModel(modelId, intent satisfies LogicalModelSimulationIntentDTO)
      return {
        modelId: wire.model_id,
        capability: wire.capability,
        operation: wire.operation,
        productMatch: wire.product_match,
        productMatchReasons: wire.product_match_reasons ?? [],
        selectedRouteId: wire.selected_route_id ?? '',
        candidates: (wire.candidates ?? []).map((candidate) => ({
          routeId: candidate.route_id,
          channelModelId: candidate.channel_model_id,
          channelId: candidate.channel_id,
          enabled: candidate.enabled,
          priority: candidate.priority,
          weight: candidate.weight,
          channelEnabled: candidate.channel_enabled,
          channelModelEnabled: candidate.channel_model_enabled,
          capabilityConfig: candidate.capability_config ?? null,
          inPool: candidate.in_pool,
          matched: candidate.matched,
          selected: candidate.selected,
          reasons: candidate.reasons ?? [],
        })),
        errorCategory: wire.error_category ?? '',
      }
    },
  }

  // ── PaymentOrderPorts 轴实现 ───────────────────────────────────────────
  const axisPaymentOrder: PaymentOrderPorts = {
    listPayments: fallback.listPayments,
    listPaymentReconciliations: fallback.listPaymentReconciliations,
    listPaymentReconciliationItems: fallback.listPaymentReconciliationItems,
    exportPaymentOrdersCsv: fallback.exportPaymentOrdersCsv,
    exportPaymentRunsCsv: fallback.exportPaymentRunsCsv,
    exportPaymentItemsCsv: fallback.exportPaymentItemsCsv,
    runPaymentReconciliation: fallback.runPaymentReconciliation,
    queryPaymentOrder: fallback.queryPaymentOrder,
    closePaymentOrder: fallback.closePaymentOrder,
    refundPaymentOrder: fallback.refundPaymentOrder,
  }

  // ── PaymentChannelPorts 轴实现 ───────────────────────────────────────────
  const axisPaymentChannel: PaymentChannelPorts = {
    listPaymentChannelCatalog: fallback.listPaymentChannelCatalog,
    listPaymentChannelConfigs: fallback.listPaymentChannelConfigs,
    getPaymentChannelConfig: fallback.getPaymentChannelConfig,
    savePaymentChannelConfig: fallback.savePaymentChannelConfig,
    enablePaymentChannel: fallback.enablePaymentChannel,
    probePaymentChannel: fallback.probePaymentChannel,
    getPaymentSettings: fallback.getPaymentSettings,
    updatePaymentSettings: fallback.updatePaymentSettings,
    listPaymentProducts: fallback.listPaymentProducts,
    createPaymentProduct: fallback.createPaymentProduct,
    updatePaymentProduct: fallback.updatePaymentProduct,
    activatePaymentProduct: fallback.activatePaymentProduct,
  }

  // ── BillingPorts 轴实现 ───────────────────────────────────────────
  const axisBilling: BillingPorts = {
    listCreditOperations: fallback.listCreditOperations,
    listRedemptionCodes: fallback.listRedemptionCodes,
    listRedeemCodes: fallback.listRedeemCodes,
    listBillingOrders: fallback.listBillingOrders,
    // 写轴透传：只在注入真实 billing 写端口时覆盖 fallback，未注入不伪造成功。
    disableRedemptionBatch: billingCreditWrite
      ? (id: string, note?: string) => billingCreditWrite.disableRedemptionBatch(id, note)
      : fallback.disableRedemptionBatch,
    disableRedemptionCode: billingCreditWrite
      ? (id: string, note?: string) => billingCreditWrite.disableRedemptionCode(id, note)
      : fallback.disableRedemptionCode,
    createRedeemBatch: fallback.createRedeemBatch,
    resolveBillingOrder: fallback.resolveBillingOrder,
    resolveBillingOrdersBatch: fallback.resolveBillingOrdersBatch,
    grantCredits: billingCreditWrite
      ? (userId: string, amountMicrocredits: number, memo?: string) =>
          billingCreditWrite.grantCredits(userId, amountMicrocredits, memo)
      : fallback.grantCredits,
    getCreditPolicy: billingCreditWrite?.getCreditPolicy
      ? () => billingCreditWrite.getCreditPolicy!()
      : fallback.getCreditPolicy,
    saveCreditPolicy: billingCreditWrite?.saveCreditPolicy
      ? (policy, expectedRevision) =>
          billingCreditWrite.saveCreditPolicy!(policy, expectedRevision)
      : fallback.saveCreditPolicy,
    resetCreditPolicy: billingCreditWrite?.resetCreditPolicy
      ? (expectedRevision) => billingCreditWrite.resetCreditPolicy!(expectedRevision)
      : fallback.resetCreditPolicy,
    // 成本/利润概览读轴透传：未注入沿用 fallback 的 null 回退，不造假零值。
    getOrderMetrics: billingMetrics
      ? (query) => billingMetrics.getOrderMetrics(query)
      : fallback.getOrderMetrics,
  }

  // ── SkillToolPorts 轴实现 ───────────────────────────────────────────
  const axisSkillTool: SkillToolPorts = {
    async listWorkbenchTools(): Promise<AdminListPage<AdminRow>> {
      // 管理员全量目录（含 disabled）；失败分类错误原样抛出，由取数 hook 落 unavailable 空态。
      const tools = await workbench.listAdminTools()
      return { rows: tools.map(workbenchToolToRow), total: tools.length, page: 1 }
    },

    async listSkills(query?: AdminSkillQuery): Promise<AdminListPage<AdminRow>> {
      if (skillsAdmin === undefined) return fallback.listSkills(query)
      const page = await skillsAdmin.listAdminSkills({
        page: query?.page ?? 1,
        pageSize: query?.pageSize ?? 50,
        keyword: query?.keyword,
        status: query?.status,
        scope: query?.scope,
        tag: query?.tag,
      })
      return {
        rows: page.items.map((item) => ({
          id: item.id,
          name: item.name,
          kind: item.scope,
          status: item.status,
          time: item.updatedAt,
          summary: item.summary,
          slug: item.slug,
          versionLabel: item.versionLabel,
          fileCount: item.fileCount,
          revision: item.revision,
        })),
        total: page.total,
        page: page.page,
      }
    },
    async getAdminSkill(id: string): Promise<AdminSkillDetail | null> {
      if (skillsAdmin === undefined) return fallback.getAdminSkill(id)
      try {
        const detail = await skillsAdmin.getAdminSkill(id)
        return skillDetailToAdmin(detail)
      } catch {
        return null
      }
    },
    async updateAdminSkill(
      id: string,
      draft: AdminSkillUpdateDraft,
    ): Promise<AdminSkillDetailResult> {
      if (skillsAdmin === undefined) return fallback.updateAdminSkill(id, draft)
      try {
        const detail = await skillsAdmin.updateAdminSkill(id, draft)
        return { ok: true, detail: skillDetailToAdmin(detail) }
      } catch (err) {
        return { ok: false, ...classifiedFailure(err) }
      }
    },
    async updateAdminSkillStatus(
      id: string,
      status: AdminSkillStatus,
      expectedRevision?: number,
    ): Promise<AdminSkillSummaryResult> {
      if (skillsAdmin === undefined) {
        return fallback.updateAdminSkillStatus(id, status, expectedRevision)
      }
      try {
        const item = await skillsAdmin.updateAdminSkillStatus(id, { status, expectedRevision })
        return { ok: true, item: skillSummaryToAdmin(item) }
      } catch (err) {
        return { ok: false, ...classifiedFailure(err) }
      }
    },
    async deleteAdminSkill(id: string): Promise<AdminActionResult> {
      if (skillsAdmin === undefined) return fallback.deleteAdminSkill(id)
      try {
        await skillsAdmin.deleteAdminSkill(id)
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },
    async readAdminSkillFiles(id: string): Promise<AdminSkillFilesResult | null> {
      if (skillsAdmin === undefined) return fallback.readAdminSkillFiles(id)
      try {
        const res = await skillsAdmin.readAdminSkillFiles(id)
        return skillFilesToAdmin(res)
      } catch {
        return null
      }
    },
    async saveAdminSkillFiles(
      id: string,
      draft: AdminSkillSaveFilesDraft,
    ): Promise<AdminSkillFilesSaveResult> {
      if (skillsAdmin === undefined) return fallback.saveAdminSkillFiles(id, draft)
      try {
        const res = await skillsAdmin.saveAdminSkillFiles(id, draft)
        return { ok: true, result: skillFilesToAdmin(res) }
      } catch (err) {
        return { ok: false, ...classifiedFailure(err) }
      }
    },
    async getAdminCuration(): Promise<AdminSkillCurationSnapshot | null> {
      if (skillsAdmin === undefined) return fallback.getAdminCuration()
      try {
        const snap = await skillsAdmin.getAdminCuration()
        return curationToAdmin(snap)
      } catch {
        return null
      }
    },
    async updateAdminCuration(
      draft: AdminSkillCurationUpdateDraft,
    ): Promise<AdminSkillCurationResult> {
      if (skillsAdmin === undefined) return fallback.updateAdminCuration(draft)
      try {
        const snap = await skillsAdmin.updateAdminCuration(draft)
        return { ok: true, snapshot: curationToAdmin(snap) }
      } catch (err) {
        return { ok: false, ...classifiedFailure(err) }
      }
    },
    async getAgentSkillDefaults(
      scope?: AdminSkillDefaultScope,
    ): Promise<AdminAgentSkillDefaultsSnapshot | null> {
      if (skillsAdmin === undefined) return fallback.getAgentSkillDefaults(scope)
      try {
        const snap = await skillsAdmin.getAgentSkillDefaults(scope)
        return defaultsToAdmin(snap)
      } catch {
        return null
      }
    },
    async updateAgentSkillDefaults(
      draft: AdminAgentSkillDefaultsUpdateDraft,
    ): Promise<AdminAgentSkillDefaultsResult> {
      if (skillsAdmin === undefined) return fallback.updateAgentSkillDefaults(draft)
      try {
        const snap = await skillsAdmin.updateAgentSkillDefaults(draft)
        return { ok: true, snapshot: defaultsToAdmin(snap) }
      } catch (err) {
        return { ok: false, ...classifiedFailure(err) }
      }
    },
    async listSkillCategories(): Promise<AdminListPage<AdminRow>> {
      if (skillsAdmin === undefined) return fallback.listSkillCategories()
      const curation = await skillsAdmin.getAdminCuration()
      const rows: AdminRow[] = curation.categories.map((cat) => ({
        id: cat.id,
        name: cat.name,
        kind: cat.rootTag,
        description: cat.enabled ? 'enabled' : 'disabled',
        rootTag: cat.rootTag,
        sortOrder: cat.sortOrder,
        enabled: cat.enabled,
      }))
      return { rows, total: rows.length, page: 1 }
    },
    listAgentLessons: fallback.listAgentLessons,
  }

  // ── PolicySettingPorts 轴实现 ───────────────────────────────────────────
  const axisPolicySetting: PolicySettingPorts = {
    async getPolicySetting(scope: string): Promise<AdminRow | PolicySettingUnavailable> {
      if (scope === 'access') return readAccess(policySettings)
      if (scope === REFERRAL_SETTINGS_SCOPE) return readReferralSettings(policySettings)
      const setting = await policySettings.get(scope)
      if (setting === null) return null
      const shape = POLICY_SHAPE_BY_SCOPE.get(scope)
      return shape === undefined
        ? passthroughRow(setting)
        : policyShapeToRow(shape, setting.value, setting.revision)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number | Record<string, number>,
    ): Promise<AdminWriteResult> {
      if (scope === 'access') {
        const expectedByKey =
          typeof expectedRevision === 'object' && expectedRevision !== null ? expectedRevision : undefined
        return saveAccess(policySettings, draft, expectedByKey)
      }
      if (scope === REFERRAL_SETTINGS_SCOPE) {
        const expectedByKey =
          typeof expectedRevision === 'object' && expectedRevision !== null ? expectedRevision : undefined
        return saveReferralSettings(policySettings, draft, expectedByKey)
      }
      try {
        const expected = typeof expectedRevision === 'number' ? expectedRevision : undefined
        const shape = POLICY_SHAPE_BY_SCOPE.get(scope)
        const value = shape === undefined ? stripRevision(draft) : policyShapeToValue(shape, draft)
        const stored = await policySettings.set(scope, value, expected)
        return { ok: true, key: stored.key, revision: stored.revision }
      } catch (err) {
        const classified = err as Partial<PolicySettingsError>
        return {
          ok: false,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },

  }

  // ── AssetResourcePorts 轴实现 ───────────────────────────────────────────
  const axisAssetResource: AssetResourcePorts = {
    async listStorageResources(query?: AdminStorageResourceQuery) {
      const page = await assetsAdmin.listResources(toFilter(query))
      return { rows: page.items.map(resourceToRow), total: page.total, page: page.page }
    },

    async deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary> {
      const result = await assetsAdmin.deleteResources(ids)
      return {
        deleted: result.deleted,
        failed: result.failed,
        referenced: result.referenced,
        references: (result.references ?? []).map((reference: AssetAdminReference) => ({
          resourceId: reference.resource_id,
          kind: reference.kind,
          id: reference.id,
          title: reference.title,
        })),
        referenceTotal: result.reference_total ?? 0,
      }
    },

    async readStorageResourceFile(id: string): Promise<Blob | AssetResourceUnavailable> {
      try {
        return await assetsAdmin.readResourceFile(id)
      } catch {
        return null
      }
    },

  }

  // ── AssetJobPorts 轴实现 ───────────────────────────────────────────
  const axisAssetJob: AssetJobPorts = {
    async listOffloadJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | AssetJobUnavailable> {
      try {
        const page = await assetsAdmin.listOffloadJobs({
          status: query?.status,
          page: query?.page,
          page_size: query?.pageSize,
        })
        return { rows: page.items.map(offloadJobToRow), total: page.total, page: page.page }
      } catch {
        return null
      }
    },

    async listDeletionJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | AssetJobUnavailable> {
      try {
        const page = await assetsAdmin.listDeletionJobs({
          status: query?.status,
          page: query?.page,
          page_size: query?.pageSize,
        })
        return { rows: page.items.map(deletionJobToRow), total: page.total, page: page.page }
      } catch {
        return null
      }
    },

  }

  // ── PlatformStoragePorts 轴实现 ───────────────────────────────────────────
  const axisPlatformStorage: PlatformStoragePorts = {
    async getPlatformStorageConfig(): Promise<AdminPlatformStorageConfig | PlatformStorageUnavailable> {
      if (!policySettings.getConfig) return null
      try {
        const config = await policySettings.getConfig()
        return platformConfigToAdmin(config)
      } catch {
        return null
      }
    },

    async savePlatformStorageConfig(
      draft: AdminPlatformStorageDraft,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (!policySettings.saveConfig) return { ok: false, kind: 'unavailable', message: '' }
      try {
        const stored = await policySettings.saveConfig(platformDraftToInput(draft), expectedRevision)
        return { ok: true, key: 'storage', revision: stored.revision }
      } catch (err) {
        const classified = err as Partial<PolicySettingsError>
        return {
          ok: false,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },

    async testPlatformStorageConfig(
      draft: AdminPlatformStorageDraft,
    ): Promise<AdminPlatformStorageProbe | PlatformStorageUnavailable> {
      if (!policySettings.testConfig) return null
      try {
        const verdict = await policySettings.testConfig(platformDraftToInput(draft))
        return platformVerdictToAdmin(verdict)
      } catch {
        return null
      }
    },

    async testStorageConnection(): Promise<AdminProbeSummary | PlatformStorageUnavailable> {
      try {
        const probe = await assetsAdmin.testPlatformStorage()
        return probeToSummary(probe)
      } catch {
        return null
      }
    },

    async storageStats(): Promise<AdminStorageResourceStats | PlatformStorageUnavailable> {
      try {
        return statsToSummary(await assetsAdmin.storageStats())
      } catch {
        return null
      }
    },

  }

  // ── StorageQuotaPorts 轴实现 ───────────────────────────────────────────
  const axisStorageQuota: StorageQuotaPorts = {
    async getUserStorageOverview(userId: string): Promise<AdminStorageOverviewView | StorageQuotaUnavailable> {
      if (storageQuota === undefined) return fallback.getUserStorageOverview(userId)
      try {
        const overview = await storageQuota.overview(userId)
        return overviewToView(overview, new Date())
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不造假空账本。
        return null
      }
    },

    async issueUserStorageGrant(
      userId: string,
      draft: AdminStorageGrantDraft,
    ): Promise<AdminWriteResult> {
      if (storageQuota === undefined) return fallback.issueUserStorageGrant(userId, draft)
      try {
        const grant = await storageQuota.issueGrant(userId, {
          bytes: draft.bytes,
          durationDays: draft.durationDays,
          note: draft.note.trim(),
          ...(draft.referenceKey ? { referenceKey: draft.referenceKey.trim() } : {}),
        })
        return { ok: true, key: grant.id, revision: null }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

    async revokeUserStorageGrant(
      userId: string,
      grantId: string,
      reason: string,
    ): Promise<AdminWriteResult> {
      if (storageQuota === undefined) return fallback.revokeUserStorageGrant(userId, grantId, reason)
      try {
        await storageQuota.revokeGrant(userId, grantId, reason.trim())
        return { ok: true, key: grantId, revision: null }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

  }

  // ── StorageQuotaPolicyPorts 轴实现 ─────────────────────────────────────
  const axisStorageQuotaPolicy: StorageQuotaPolicyPorts = {
    async getStorageQuotaPolicy(): Promise<AdminStorageQuotaPolicySnapshot | StorageQuotaPolicyUnavailable> {
      if (storageQuota === undefined || typeof storageQuota.getPolicy !== 'function') {
        return fallback.getStorageQuotaPolicy()
      }
      try {
        return await storageQuota.getPolicy()
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不造假默认策略。
        return null
      }
    },

    async saveStorageQuotaPolicy(
      policy: AdminStorageQuotaPolicy,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (storageQuota === undefined || typeof storageQuota.savePolicy !== 'function') {
        return fallback.saveStorageQuotaPolicy(policy, expectedRevision)
      }
      try {
        const snapshot = await storageQuota.savePolicy(policy, expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

    async resetStorageQuotaPolicy(expectedRevision: number): Promise<AdminWriteResult> {
      if (storageQuota === undefined || typeof storageQuota.resetPolicy !== 'function') {
        return fallback.resetStorageQuotaPolicy(expectedRevision)
      }
      try {
        const snapshot = await storageQuota.resetPolicy(expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

  }

  // ── TaskPolicyPorts 轴实现 ─────────────────────────────────────────────
  const axisTaskPolicy: TaskPolicyPorts = {
    async getTaskPolicy(): Promise<AdminTaskPolicySnapshot | TaskPolicyUnavailable> {
      if (taskAdmin === undefined || typeof taskAdmin.getPolicy !== 'function') {
        return fallback.getTaskPolicy()
      }
      try {
        return await taskAdmin.getPolicy()
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不造假默认策略。
        return null
      }
    },

    async saveTaskPolicy(
      policy: AdminTaskPolicy,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (taskAdmin === undefined || typeof taskAdmin.savePolicy !== 'function') {
        return fallback.saveTaskPolicy(policy, expectedRevision)
      }
      try {
        const snapshot = await taskAdmin.savePolicy(policy, expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

    async resetTaskPolicy(expectedRevision: number): Promise<AdminWriteResult> {
      if (taskAdmin === undefined || typeof taskAdmin.resetPolicy !== 'function') {
        return fallback.resetTaskPolicy(expectedRevision)
      }
      try {
        const snapshot = await taskAdmin.resetPolicy(expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

  }

  // ── IdentityPolicyPorts 轴实现 ─────────────────────────────────────────
  const axisIdentityPolicy: IdentityPolicyPorts = {
    async getIdentityPolicy(): Promise<AdminIdentityPolicySnapshot | IdentityPolicyUnavailable> {
      if (typeof identityAdmin.getPolicy !== 'function') {
        return fallback.getIdentityPolicy()
      }
      try {
        return await identityAdmin.getPolicy()
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不造假默认策略。
        return null
      }
    },

    async saveIdentityPolicy(
      policy: AdminIdentityPolicy,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (typeof identityAdmin.savePolicy !== 'function') {
        return fallback.saveIdentityPolicy(policy, expectedRevision)
      }
      try {
        const snapshot = await identityAdmin.savePolicy(policy, expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

    async resetIdentityPolicy(expectedRevision: number): Promise<AdminWriteResult> {
      if (typeof identityAdmin.resetPolicy !== 'function') {
        return fallback.resetIdentityPolicy(expectedRevision)
      }
      try {
        const snapshot = await identityAdmin.resetPolicy(expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

  }

  // ── ModelDefaultsPorts 轴实现 ─────────────────────────────────────────
  const axisIdentityActivity: IdentityActivityPorts = {
    async getActivityMetrics(
      days?: number,
    ): Promise<AdminActivityMetrics | IdentityActivityUnavailable> {
      if (typeof identityAdmin.getActivityMetrics !== 'function') {
        return fallback.getActivityMetrics()
      }
      try {
        const wire = await identityAdmin.getActivityMetrics(days)
        return activityMetricsFromWire(wire)
      } catch {
        // 未接通 / 读库失败 / 503：归一 null，面板展示不可用，不造假零值或假趋势。
        return null
      }
    },
  }

  const axisModelDefaults: ModelDefaultsPorts = {
    async getModelDefaults(): Promise<AdminModelDefaultsView | ModelDefaultsUnavailable> {
      if (modelDefaults === undefined || typeof modelDefaults.listSystemDefaults !== 'function') {
        return fallback.getModelDefaults()
      }
      try {
        // 默认行与模型候选并行读；任一失败即整轴不可用（不拿半份数据造槽位）。
        const [defaults, models] = await Promise.all([
          modelDefaults.listSystemDefaults(),
          groups.listModels(),
        ])
        return {
          defaults: defaults.map((row) => ({
            capability: row.capability,
            modelId: row.modelId,
            revision: row.revision,
          })),
          options: models.map((model) => ({
            id: model.id,
            code: model.code,
            name: model.name,
            capability: model.capability,
            enabled: model.enabled,
          })),
        }
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不把「读不到」当成「全部未设置」。
        return null
      }
    },

    async saveModelDefault(
      capability: string,
      modelId: string,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (modelDefaults === undefined || typeof modelDefaults.setSystemDefault !== 'function') {
        return fallback.saveModelDefault(capability, modelId, expectedRevision)
      }
      try {
        const row = await modelDefaults.setSystemDefault(capability, modelId, expectedRevision)
        return { ok: true, key: row.capability, revision: row.revision }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

  }

  // ── AssetsPolicyPorts 轴实现 ───────────────────────────────────────────
  const axisAssetsPolicy: AssetsPolicyPorts = {
    async getAssetsPolicy(): Promise<AdminAssetsPolicySnapshot | AssetsPolicyUnavailable> {
      if (typeof assetsAdmin.getPolicy !== 'function') {
        return fallback.getAssetsPolicy()
      }
      try {
        return await assetsAdmin.getPolicy()
      } catch {
        // 读轴失败 / 未接通：返回 null，面板展示不可用，不造假默认策略。
        return null
      }
    },

    async saveAssetsPolicy(
      policy: AdminAssetsPolicy,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      if (typeof assetsAdmin.savePolicy !== 'function') {
        return fallback.saveAssetsPolicy(policy, expectedRevision)
      }
      try {
        const snapshot = await assetsAdmin.savePolicy(policy, expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

    async resetAssetsPolicy(expectedRevision: number): Promise<AdminWriteResult> {
      if (typeof assetsAdmin.resetPolicy !== 'function') {
        return fallback.resetAssetsPolicy(expectedRevision)
      }
      try {
        const snapshot = await assetsAdmin.resetPolicy(expectedRevision)
        return { ok: true, key: 'policy', revision: snapshot.revision }
      } catch (err) {
        return assetsGrantErrorToResult(err)
      }
    },

  }

  // ── AnnouncementPorts 轴实现 ───────────────────────────────────────────
  const axisAnnouncement: AnnouncementPorts = {
    async listAnnouncements(query?: AdminAnnouncementQuery): Promise<AdminListPage<AdminRow>> {
      const page = await announcements.listAnnouncements({
        page: query?.page,
        page_size: query?.pageSize,
        keyword: query?.keyword,
        status: query?.status,
      })
      return { rows: page.items.map(announcementToRow), total: page.total, page: page.page }
    },

    async listBannerAnnouncements(query?: AdminBannerQuery): Promise<AdminListPage<AdminRow>> {
      const page = await announcements.listBanners({
        page: query?.page,
        page_size: query?.pageSize,
        keyword: query?.keyword,
        status: query?.status,
      })
      return { rows: page.items.map(bannerToRow), total: page.total, page: page.page }
    },

    async createAnnouncement(input: AnnouncementWriteInput): Promise<AdminWriteResult> {
      try {
        const created = await announcements.createAnnouncement(announcementToWire(input))
        return { ok: true, key: created.id, revision: created.revision }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async updateAnnouncement(
      id: string,
      input: AnnouncementWriteInput,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      try {
        const updated = await announcements.updateAnnouncement(
          id,
          announcementToWire(input),
          expectedRevision,
        )
        return { ok: true, key: updated.id, revision: updated.revision }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async closeAnnouncement(id: string, expectedRevision: number): Promise<AdminWriteResult> {
      try {
        const closed = await announcements.closeAnnouncement(id, expectedRevision)
        return { ok: true, key: closed.id, revision: closed.revision }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async createBanner(input: BannerWriteInput): Promise<AdminWriteResult> {
      try {
        const created = await announcements.createBanner(bannerToWire(input))
        return { ok: true, key: created.id, revision: created.revision }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async updateBanner(
      id: string,
      input: BannerWriteInput,
      expectedRevision: number,
    ): Promise<AdminWriteResult> {
      try {
        const updated = await announcements.updateBanner(
          id,
          bannerToWire(input),
          expectedRevision,
        )
        return { ok: true, key: updated.id, revision: updated.revision }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async deleteBanner(id: string): Promise<AdminWriteResult> {
      try {
        await announcements.deleteBanner(id)
        // 删除是无实体版本的动作：后端只回执 deleted:true，成功不携带存储版本，显式 null。
        return { ok: true, key: id, revision: null }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

  }

  // ── AnalyticsPorts 轴实现 ───────────────────────────────────────────
  const axisAnalytics: AnalyticsPorts = {
    async getAnalyticsOverview(): Promise<AnalyticsOverview | AnalyticsUnavailable> {
      try {
        // 分析聚合缺省最近 30 天：不带筛选键，由后端取默认区间。
        const overview = await channelAdmin.logAnalytics()
        return analyticsOverviewFromWire(overview)
      } catch {
        // 分类化失败 / 未接通归一为 null，看板走空态，不造假指标。
        return null
      }
    },

    async listAnalyticsLogs(query: AnalyticsLogQuery): Promise<AdminListPage<AdminRow>> {
      const page = await channelAdmin.listLogs(toCallLogQuery(query))
      return { rows: page.items.map(callLogToRow), total: page.total, page: page.page }
    },

    async getCallLogDetail(id: string): Promise<AdminRow | AnalyticsUnavailable> {
      const record = await channelAdmin.logDetail(id)
      return callLogToRow(record)
    },

    async getCallLogStats(query: AnalyticsLogQuery): Promise<AnalyticsLogStats | AnalyticsUnavailable> {
      const stats = await channelAdmin.logStats(toCallLogQuery(query))
      return {
        total: stats.total,
        succeeded: stats.succeeded,
        failed: stats.failed,
        avgLatencyMs: stats.avg_latency_ms,
      }
    },

    async readCallLogMedia(id: string): Promise<Blob | AnalyticsUnavailable> {
      try {
        return await channelAdmin.logMedia(id)
      } catch {
        // 无媒体 / 404 / 分类化失败归一为 null，UI 不假装成功。
        return null
      }
    },
    async exportCallLogsCsv(query: AnalyticsLogQuery, signal?: AbortSignal): Promise<Blob | AnalyticsUnavailable> {
      try {
        // 导出按当前筛选导出全部命中行（后端上限 200 行 / 次），不把当前页当作筛选条件。
        return await channelAdmin.exportLogsCsv(
          { ...toCallLogFilters(query), page: 1, page_size: CALL_LOG_EXPORT_LIMIT },
          signal,
        )
      } catch {
        // 分类化失败（含 forbidden / 网络 / abort）归一为不可用，不吞成假文件。
        return null
      }
    },

    async recoverCallLogMedia(draft: CallLogRecoveryDraft): Promise<CallLogRecoveryReceipt | AnalyticsUnavailable> {
      if (typeof channelAdmin.recoverMedia !== 'function') return null
      try {
        const result = await channelAdmin.recoverMedia(draft.logId, recoveryRequestFromDraft(draft))
        return receiptFromWire({ log_id: result.log_id, task_id: result.task_id, result })
      } catch {
        // 分类化失败 / 链路未接通归一为 null，不伪造成功回执。
        return null
      }
    },

    async recoverCallLogUrl(
      draft: CallLogUrlRecoveryDraft,
    ): Promise<CallLogRecoveryReceipt | AnalyticsUnavailable> {
      if (typeof channelAdmin.recoverUrl !== 'function') return null
      try {
        const result = await channelAdmin.recoverUrl(draft.logId, urlRecoveryRequestFromDraft(draft))
        return receiptFromWire({ log_id: result.log_id, task_id: result.task_id, result })
      } catch {
        // 分类化失败 / 链路未接通归一为 null，不伪造成功回执。
        return null
      }
    },

    async recoverCallLogMediaBatch(
      drafts: CallLogRecoveryDraft[],
    ): Promise<CallLogRecoveryBatchResult | AnalyticsUnavailable> {
      if (typeof channelAdmin.recoverMediaBatch !== 'function') return null
      try {
        const body: CallLogMediaRecoveryBatchRequestDTO = {
          items: drafts.map((draft) => ({
            log_id: draft.logId,
            ...recoveryRequestFromDraft(draft),
          })),
        }
        const result = await channelAdmin.recoverMediaBatch(body)
        return { items: result.items.map(receiptFromWire) }
      } catch {
        return null
      }
    },

    async queryCallLogUpstreamTask(draft: CallLogUpstreamTaskDraft): Promise<CallLogUpstreamTaskOutcome> {
      if (typeof channelAdmin.queryUpstreamTask !== 'function') {
        return { ok: false, reason: 'unavailable' }
      }
      try {
        const wire = await channelAdmin.queryUpstreamTask(draft.logId, queryUpstreamInputFromDraft(draft))
        return { ok: true, task: upstreamTaskFromWire(wire) }
      } catch (err) {
        // 失败按 HTTP status 分类为原因，UI 据此展示分类文案，不吞成通用不可用。
        return { ok: false, reason: queryTaskReasonFromError(err) }
      }
    },

    async queryCallLogUpstreamTaskBatch(
      drafts: CallLogUpstreamTaskDraft[],
    ): Promise<CallLogUpstreamTaskBatchResult | AnalyticsUnavailable> {
      if (typeof channelAdmin.queryUpstreamTaskBatch !== 'function') return null
      try {
        const body: CallLogQueryUpstreamBatchRequestDTO = {
          items: drafts.map((draft) => ({
            log_id: draft.logId,
            ...queryUpstreamInputFromDraft(draft),
          })),
        }
        const result = await channelAdmin.queryUpstreamTaskBatch(body)
        return { items: result.items.map(upstreamReceiptFromWire) }
      } catch {
        // 批量查询链路未接通 / 失败归一为 null，UI 保持禁用 / 空态。
        return null
      }
    },

  }

  // ── ProviderCatalogPorts 轴实现 ────────────────────────────────────────
  const axisProviderCatalog: Pick<
    AdminPorts,
    | 'getProviderCatalog'
    | 'refreshProviderCatalog'
    | 'verifyProviderCatalogKey'
    | 'installProviderCatalog'
  > = {
    async getProviderCatalog() {
      if (providerCatalog === undefined) return fallback.getProviderCatalog()
      try {
        return { ok: true, catalog: providerCatalogViewFromDto(await providerCatalog.getCatalog()) }
      } catch (err) {
        return providerCatalogFailureFromError(err)
      }
    },

    async refreshProviderCatalog() {
      if (providerCatalog === undefined) return fallback.refreshProviderCatalog()
      try {
        return { ok: true, catalog: providerCatalogViewFromDto(await providerCatalog.refreshCatalog()) }
      } catch (err) {
        return providerCatalogFailureFromError(err)
      }
    },

    async verifyProviderCatalogKey(providerId, apiKey) {
      if (providerCatalog === undefined) return fallback.verifyProviderCatalogKey(providerId, apiKey)
      try {
        return {
          ok: true,
          result: providerCatalogVerifyFromDto(await providerCatalog.verifyKey(providerId, apiKey)),
        }
      } catch (err) {
        return providerCatalogFailureFromError(err)
      }
    },

    async installProviderCatalog(providerId, draft) {
      if (providerCatalog === undefined) return fallback.installProviderCatalog(providerId, draft)
      try {
        const receipt = await providerCatalog.install(
          providerId,
          providerCatalogInstallDraftToWire(draft),
        )
        return { ok: true, receipt: providerCatalogInstallReceiptFromDto(receipt) }
      } catch (err) {
        return providerCatalogFailureFromError(err)
      }
    },
  }

  return {
    ...axisUser,
    ...axisUserGroup,
    ...axisUserInspection,
    ...axisAffiliate,
    ...axisAudit,
    ...axisMail,
    ...axisProvider,
    ...axisPriceTier,
    ...axisModelBatch,
    ...axisProviderProbe,
    ...axisModelCatalog,
    ...axisLogicalSimulation,
    ...axisPaymentOrder,
    ...axisPaymentChannel,
    ...axisBilling,
    ...axisSkillTool,
    ...axisPolicySetting,
    ...axisAssetResource,
    ...axisAssetJob,
    ...axisPlatformStorage,
    ...axisStorageQuota,
    ...axisStorageQuotaPolicy,
    ...axisTaskPolicy,
    ...axisIdentityPolicy,
    ...axisIdentityActivity,
    ...axisModelDefaults,
    ...axisAssetsPolicy,
    ...axisAnnouncement,
    ...axisAnalytics,
    ...axisFeedback,
    ...axisSystemPerformance,
    ...axisProviderCatalog,
  }
}
