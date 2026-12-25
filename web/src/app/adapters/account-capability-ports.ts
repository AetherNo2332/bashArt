import type { BillingSelfReadPort } from '@/capabilities/billing'
import type {
  SaveUserOSSRequest,
  UserOSSConfig,
  UserOSSSettingsPort,
  UserOSSSettingsView,
  UserOSSTestResult,
} from '@/capabilities/assets'
import type {
  FeedbackDTO as CapabilityFeedbackDTO,
  FeedbackUserPort,
} from '@/capabilities/feedback'
import type { IdentityAdapter, IdentityError } from '@/capabilities/identity'
import type {
  LogicalModelCatalogPort,
  LogicalModelDefaultsPort,
  LogicalModelError,
} from '@/capabilities/logicalmodel'
import type { PolicySettingsPublicPort } from '@/capabilities/policysettings'
import type {
  StorageQuotaGrant,
  StorageQuotaStatus,
  StorageQuotaUserReadPort,
} from '@/capabilities/storage-quota'
import { toFiniteNumber } from '@/foundation/normalize'
import {
  microcreditsToCredits,
  resolveStorageGrantStatus,
  type AccountFeatureFlags,
  type AccountPorts,
  type AccountProfile,
  type AccountStorageGrantEntry,
  type AccountStorageUsage,
  type AccountUserOSSConfig,
  type AccountUserOSSDraft,
  type AccountUserOSSProbe,
  type AccountUserOSSSettings,
  type AccountWriteResult,
  type FeedbackDraft,
  type FeedbackItem,
  type FeedbackListResult,
  type FeedbackStatus,
  type FeedbackSubmitResult,
  type ModelDefaultOption,
  type ModelUnit,
  type WalletBalance,
  type WalletLedgerEntry,
} from '@/features/account'

/**
 * identity / billing 能力包 → account 域端口翻译（装配层）。
 *
 * 接通后端真实存在的链路：
 * - identity `GET /identity/profile`：资料投影（含邮箱验证状态与联邦绑定提供方）；
 * - `POST /identity/password`：改密；
 * - `POST /identity/codes`：改邮箱验证码（带当前密码重认证）；
 * - `POST /identity/email`：改邮箱；
 * - `POST /identity/avatar`：头像上传；
 * - `POST /identity/oauth/begin`：第三方重绑定跳转；
 * - billing `GET /billing/account`（本人余额）与 `GET /billing/ledger`（本人流水）。
 *
 * 其余账号能力（偏好 / 提示词模板 / Agent 记忆 / 诊断）在当前装配无对应端点，
 * 保持 fallback（不伪造成功）。反馈（`POST /feedbacks` / `GET /feedbacks/mine`）经可选
 * 尾部参数 `feedback?: FeedbackUserPort` 注入，未传时回落 fallback。
 *
 * 头像 blob URL 的生命周期由面板在读取头像时装配；端口不持有 object URL。
 */
export type AccountIdentityCapability = Pick<
  IdentityAdapter,
  | 'getProfile'
  | 'getAvatar'
  | 'updateAvatar'
  | 'requestCode'
  | 'changePassword'
  | 'changeEmail'
  | 'begin'
>
export type AccountBillingCapability = Pick<BillingSelfReadPort, 'account' | 'ledger'>
export type AccountPolicyCapability = Pick<PolicySettingsPublicPort, 'getFeatures'>
/** 模型默认设定所需能力：公共目录候选 + 当前用户默认值读写；只取真实能力包门面方法。 */
export type AccountLogicalModelCapability = Pick<LogicalModelCatalogPort, 'listCatalog'> &
  Pick<LogicalModelDefaultsPort, 'getDefault' | 'setDefault'>
/** 存储配额用户读轴：本人用量读模型 + 本人账本；只读，不携带管理写面。 */
export type AccountStorageQuotaCapability = Pick<StorageQuotaUserReadPort, 'status' | 'listMyGrants'>
/** 本人自带 OSS 设置轴：masked 读、追加修订保存、已保存配置自检；不回显 secret。
 * 装配入参按可选能力轴收窄：未接通的方法落空态 / 不可用回执，不造假成功。 */
export type AccountOssCapability = Partial<
  Pick<UserOSSSettingsPort, 'getSettings' | 'saveSettings' | 'testConnection'>
>

/** 后端 wire scope 值（对齐 api.ScopeSystem / api.ScopeUser），不是前端字段清单。 */
const DEFAULT_SCOPE = { system: 'system', user: 'user' } as const
/** 后端 billing_mode wire 值；未知或缺失按次计价展示。 */
const BILLING_MODE = { perToken: 'per_token', perSecond: 'per_second' } as const

function unitOf(billingMode: string | undefined): ModelUnit {
  if (billingMode === BILLING_MODE.perToken) return 'token'
  if (billingMode === BILLING_MODE.perSecond) return 'second'
  return 'request'
}

function failure(err: unknown): { ok: false; kind: string; message: string } {
  const classified = err as Partial<IdentityError>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

function retryAfterSeconds(expiresAt: string, now: () => number): number {
  const expires = Date.parse(expiresAt)
  if (!Number.isFinite(expires)) return 0
  return Math.max(0, Math.ceil((expires - now()) / 1000))
}

function projectProfile(profile: Awaited<ReturnType<IdentityAdapter['getProfile']>>): AccountProfile {
  return {
    displayName: profile.display_name.trim() || profile.username,
    email: profile.email,
    emailVerified: profile.email_verified,
    avatarUrl: null,
    oauthProvider: profile.identity_provider ?? null,
  }
}

/** storage-quota 读模型 → account 域用量投影；数值统一归一为有限数。 */
function toStorageUsage(status: StorageQuotaStatus): AccountStorageUsage {
  return {
    usedBytes: toFiniteNumber(status.usedBytes),
    reservedBytes: toFiniteNumber(status.reservedBytes),
    effectiveBytes: toFiniteNumber(status.effectiveBytes),
    baseBytes: toFiniteNumber(status.baseBytes),
    dailyUsedBytes: toFiniteNumber(status.dailyUsedBytes),
    dailyBudgetBytes: toFiniteNumber(status.dailyBudgetBytes),
    overLimit: status.overLimit,
    graceExpired: status.graceExpired,
    readOnly: status.readOnly,
    overLimitSince: status.overLimitSince,
  }
}

/** 本人 OSS masked 配置 → account 域形状；只做 DTO 翻译，不重写后端规则。 */
function ossConfigToDomain(wire: UserOSSConfig): AccountUserOSSConfig {
  return {
    provider: wire.Provider,
    enabled: wire.Enabled,
    bucket: wire.Bucket,
    endpoint: wire.Endpoint,
    region: wire.Region,
    pathPrefix: wire.PathPrefix,
    publicBaseURL: wire.PublicBaseURL,
    cdnBaseURL: wire.CDNBaseURL,
    s3Preset: wire.S3Preset,
    pathStyle: wire.PathStyle,
    credentialConfigured: wire.CredentialConfigured,
    locationID: wire.LocationID,
    version: wire.Version,
    createdAt: wire.CreatedAt,
  }
}

/** OSS 读轴视图（配置 + 修订历史）→ account 域形状。 */
function ossSettingsToDomain(view: UserOSSSettingsView): AccountUserOSSSettings {
  return {
    config: view.Config === null ? null : ossConfigToDomain(view.Config),
    history: (view.History ?? []).map((item) => ({
      version: item.Version,
      provider: item.Provider,
      enabled: item.Enabled,
      locationID: item.LocationID,
      createdAt: item.CreatedAt,
    })),
  }
}

/** account 域 OSS 草稿 → 保存请求体；凭证成对留空由后端保留既有密封凭证。 */
function ossDraftToRequest(draft: AccountUserOSSDraft): SaveUserOSSRequest {
  return {
    Provider: draft.provider,
    Enabled: draft.enabled,
    Bucket: draft.bucket,
    Endpoint: draft.endpoint,
    Region: draft.region,
    PathPrefix: draft.pathPrefix,
    PublicBaseURL: draft.publicBaseURL,
    CDNBaseURL: draft.cdnBaseURL,
    S3Preset: draft.s3Preset,
    PathStyle: draft.pathStyle,
    AccessKeyID: draft.accessKeyID,
    SecretAccessKey: draft.secretAccessKey,
    SessionToken: draft.sessionToken,
  }
}

/** OSS 自检结论 wire → account 域形状；reason 透传后端稳定判定。 */
function ossProbeToDomain(wire: UserOSSTestResult): AccountUserOSSProbe {
  return {
    ok: wire.OK,
    message: wire.Message,
    reason: wire.Reason,
    testedAt: wire.TestedAt,
  }
}

/** 账本行 → account 域条目；状态由域内纯 presenter 按起止 / 撤销时间求值。 */
function toGrantEntry(grant: StorageQuotaGrant, now: Date): AccountStorageGrantEntry {
  return {
    id: grant.id,
    source: grant.source,
    productName: grant.productName,
    bytes: toFiniteNumber(grant.bytes),
    durationDays: toFiniteNumber(grant.durationDays),
    startsAt: grant.startsAt,
    expiresAt: grant.expiresAt,
    revokedAt: grant.revokedAt,
    note: grant.note,
    revokeReason: grant.revokeReason,
    createdAt: grant.createdAt,
    status: resolveStorageGrantStatus(grant, now),
  }
}

function toEpochMs(iso: string | null | undefined): number | null {
  if (!iso) return null
  const ms = Date.parse(iso)
  return Number.isFinite(ms) ? ms : null
}

function feedbackStatusToDomain(status: string): FeedbackStatus {
  switch (status) {
    case 'processing':
      return 'in_progress'
    case 'resolved':
      return 'resolved'
    case 'closed':
      return 'archived'
    default:
      return 'open'
  }
}

/** feedback 能力包投影 → account 域反馈条目；时间字段统一转 epoch ms。 */
function feedbackToDomain(item: CapabilityFeedbackDTO): FeedbackItem {
  return {
    id: item.id,
    category: item.kind === 'improvement' ? 'other' : item.kind,
    title: item.title,
    content: item.content,
    status: feedbackStatusToDomain(item.status),
    adminReply: item.reply ?? '',
    repliedAt: toEpochMs(item.replied_at),
    archivedAt: item.status === 'closed' ? toEpochMs(item.updated_at) : null,
    revision: 0,
    createdAt: toEpochMs(item.created_at) ?? 0,
    updatedAt: toEpochMs(item.updated_at) ?? 0,
  }
}

export function createAccountCapabilityPorts(
  identity: AccountIdentityCapability,
  billing: AccountBillingCapability,
  policy: AccountPolicyCapability,
  logicalModel: AccountLogicalModelCapability,
  storageQuota: AccountStorageQuotaCapability,
  assets: AccountOssCapability,
  fallback: AccountPorts,
  options: { now?: () => number; redirect?: (url: string) => void } = {},
  feedback?: FeedbackUserPort,
): AccountPorts {
  const now = options.now ?? (() => Date.now())
  const redirect = options.redirect ?? ((url: string) => {
    window.location.href = url
  })

  return {
    ...fallback,

    async getFeatureFlags(): Promise<AccountFeatureFlags> {
      const projection = await policy.getFeatures()
      // 未配置（`configured !== true`）时 `/features` 缺行会返回 HTTP 200 + 默认 true；
      // 与 `RequireFeature` 同口径 fail-closed：全部开关按关闭处理。
      const configured = projection.configured === true
      const features = configured ? projection.features : undefined
      // runningHub / ark-assets 暂无对应 `/features` 开关：保持隐藏（fail-closed）。
      return {
        creditsEnabled: features?.creditsEnabled === true,
        customChannelsEnabled: features?.customChannelsEnabled === true,
        frontendModelsEnabled: features?.frontendModelsEnabled === true,
        runningHubEnabled: false,
        arkAssetsEnabled: false,
      }
    },

    async getProfile(): Promise<AccountProfile | null> {
      const profile = await identity.getProfile()
      return projectProfile(profile)
    },

    async getModelDefaults(): Promise<ModelDefaultOption[]> {
      try {
        const catalog = (await logicalModel.listCatalog()).filter((model) => model.enabled)
        const capabilities = [...new Set(catalog.map((model) => model.capability))]
        const resolved = await Promise.all(
          capabilities.map((capability) => logicalModel.getDefault(capability).catch(() => null)),
        )
        const byCapability = new Map(
          capabilities.map((capability, index) => [capability, resolved[index] ?? null]),
        )
        return catalog.map((model) => {
          const current = byCapability.get(model.capability) ?? null
          const found = current?.found === true
          const isSystem = found && current.scope === DEFAULT_SCOPE.system
          const isUser = found && current.scope === DEFAULT_SCOPE.user
          return {
            id: model.id,
            label: model.name,
            capability: model.capability,
            scope: isSystem && current.modelId === model.id ? 'system' : 'custom',
            unit: unitOf(model.billing_mode),
            selected: found && current.modelId === model.id,
            // 系统默认没有 user 行，写回期望版本必须是 0；user 行带出 CAS 水位。
            revision: isUser ? current.revision : 0,
          }
        })
      } catch {
        return fallback.getModelDefaults()
      }
    },

    async updateModelDefault(
      capability: string,
      modelID: string,
      expectedRevision: number,
    ): Promise<AccountWriteResult> {
      try {
        await logicalModel.setDefault(capability, modelID, expectedRevision)
        return { ok: true }
      } catch (err) {
        const classified = err as Partial<LogicalModelError>
        return {
          ok: false,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },

    async changePassword(currentPassword: string, newPassword: string): Promise<AccountWriteResult> {
      try {
        await identity.changePassword({
          current_password: currentPassword,
          new_password: newPassword,
        })
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },

    async requestEmailCode(email: string, currentPassword: string) {
      try {
        const challenge = await identity.requestCode({
          target: email,
          channel: 'email',
          purpose: 'change_email',
          current_password: currentPassword,
        })
        return { ok: true, retryAfter: retryAfterSeconds(challenge.expires_at, now) }
      } catch (err) {
        return failure(err)
      }
    },

    async changeEmail(email: string, code: string, currentPassword: string): Promise<AccountWriteResult> {
      try {
        await identity.changeEmail({
          email,
          code,
          current_password: currentPassword,
        })
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },

    async updateAvatar(bytes: Uint8Array): Promise<AccountProfile | null> {
      try {
        await identity.updateAvatar(bytes)
        const profile = await identity.getProfile()
        return projectProfile(profile)
      } catch {
        return null
      }
    },

    async beginOAuthRebind(provider: string): Promise<AccountWriteResult> {
      try {
        const authURL = await identity.begin({
          provider,
          next_path: '/account',
          accepted_terms: true,
        })
        redirect(authURL.url)
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },
    async getWalletBalance(): Promise<WalletBalance | null> {
      const account = await billing.account()
      return {
        availableCredits: microcreditsToCredits(account.AvailableMicrocredits),
        reservedCredits: microcreditsToCredits(account.ReservedMicrocredits),
      }
    },
    async getWalletLedger(query: { limit: number; offset: number }): Promise<WalletLedgerEntry[]> {
      const page = await billing.ledger({ limit: query.limit, offset: query.offset })
      const entries = page.entries ?? []
      return entries.map((entry) => ({
        id: entry.ID,
        type: entry.EntryType,
        amountCredits: microcreditsToCredits(entry.AmountMicrocredits),
        balanceAfterCredits: microcreditsToCredits(entry.AvailableAfterMicrocredits),
        memo: entry.Memo,
        referenceKey: entry.ReferenceKey,
        orderId: entry.OrderID,
        createdAt: entry.CreatedAt ? Date.parse(entry.CreatedAt) : 0,
      }))
    },
    async getStorageUsage(): Promise<AccountStorageUsage | null> {
      try {
        return toStorageUsage(await storageQuota.status())
      } catch {
        return fallback.getStorageUsage()
      }
    },
    async listStorageGrants(): Promise<AccountStorageGrantEntry[]> {
      try {
        const nowDate = new Date(now())
        return (await storageQuota.listMyGrants()).map((grant) => toGrantEntry(grant, nowDate))
      } catch {
        return fallback.listStorageGrants()
      }
    },

    async getUserOSS(): Promise<AccountUserOSSSettings | null> {
      if (!assets.getSettings) return null
      try {
        return ossSettingsToDomain(await assets.getSettings())
      } catch {
        return null
      }
    },

    async saveUserOSS(draft: AccountUserOSSDraft): Promise<AccountWriteResult> {
      if (!assets.saveSettings) return { ok: false, kind: 'unavailable', message: '' }
      try {
        await assets.saveSettings(ossDraftToRequest(draft))
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },

    async testUserOSS(): Promise<AccountUserOSSProbe | null> {
      if (!assets.testConnection) return null
      try {
        return ossProbeToDomain(await assets.testConnection())
      } catch {
        return null
      }
    },

    async listFeedbacks(
      query?: { page?: number; pageSize?: number; status?: FeedbackStatus },
      signal?: AbortSignal,
    ): Promise<FeedbackListResult> {
      if (!feedback) return fallback.listFeedbacks(query, signal)
      try {
        const page = await feedback.myFeedbacks(
          { page: query?.page, page_size: query?.pageSize },
          signal,
        )
        const mapped = page.items.map(feedbackToDomain)
        const items = query?.status
          ? mapped.filter((item) => item.status === query.status)
          : mapped
        return {
          ok: true,
          items,
          total: query?.status ? items.length : page.total,
          page: page.page,
          pageSize: page.page_size,
        }
      } catch (err) {
        return failure(err)
      }
    },

    async submitFeedback(
      draft: FeedbackDraft,
      signal?: AbortSignal,
    ): Promise<FeedbackSubmitResult> {
      if (!feedback) return fallback.submitFeedback(draft, signal)
      try {
        const kind = draft.category === 'billing' ? 'other' : draft.category
        const created = await feedback.submitFeedback(
          {
            kind,
            title: draft.title,
            content: draft.content,
          },
          signal,
        )
        return { ok: true, item: feedbackToDomain(created) }
      } catch (err) {
        return failure(err)
      }
    },
  }
}
