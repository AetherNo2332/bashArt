import type { BillingSelfReadPort, BillingSelfWritePort } from '@/capabilities/billing'
import type {
  AssetIngestPort,
  SaveUserOSSRequest,
  UserOSSConfig,
  UserOSSSettingsPort,
  UserOSSSettingsView,
  UserOSSTestResult,
} from '@/capabilities/assets'
import type { FeedbackDTO, FeedbackUserPort } from '@/capabilities/feedback'
import type { AvatarPreset, IdentityAdapter, IdentityError } from '@/capabilities/identity'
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
  feedbackAttachmentKind,
  type AccountFeatureFlags,
  type AccountFeedbackDraft,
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
 * - billing `GET /billing/account`（本人余额）、`GET /billing/ledger`（本人流水）、
 *   `POST /billing/redeem`（自助兑换码核销）。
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
  | 'selectAvatarPreset'
  | 'resetAvatar'
  | 'requestCode'
  | 'changePassword'
  | 'changeEmail'
  | 'begin'
>
export type AccountBillingCapability = Pick<BillingSelfReadPort, 'account' | 'ledger'> &
  Pick<BillingSelfWritePort, 'redeem'>
export type AccountPolicyCapability = Pick<PolicySettingsPublicPort, 'getFeatures'>
/** 模型默认设定所需能力：公共目录候选 + 当前用户默认值读写；只取真实能力包门面方法。 */
export type AccountLogicalModelCapability = Pick<LogicalModelCatalogPort, 'listCatalog'> &
  Pick<LogicalModelDefaultsPort, 'getDefault' | 'setDefault'>
/** 存储配额用户读轴：本人用量读模型 + 本人账本；只读，不携带管理写面。 */
export type AccountStorageQuotaCapability = Pick<StorageQuotaUserReadPort, 'status' | 'listMyGrants'>
/** 本人自带 OSS 设置轴 + 反馈附件摄入轴：masked 读 / 修订保存 / 自检；附件走 reserve → 分片 → complete。
 * 装配入参按可选能力轴收窄：未接通的方法落空态 / 不可用回执，不造假成功。 */
export type AccountOssCapability = Partial<
  Pick<UserOSSSettingsPort, 'getSettings' | 'saveSettings' | 'testConnection'> &
    Pick<AssetIngestPort, 'reserve' | 'uploadChunk' | 'complete'>
>

/** 分片大小对齐后端 assets 分片会话（8 MiB）；反馈附件通常单分片。 */
const FEEDBACK_ATTACHMENT_CHUNK_SIZE = 8 << 20

/** 反馈用户轴：提交一条 + 本人列表；未接通时落空态 / 不可用回执。 */
export type AccountFeedbackCapability = Partial<
  Pick<FeedbackUserPort, 'submitFeedback' | 'myFeedbacks'>
>

/** 后端 wire scope 值（对齐 api.ScopeSystem / api.ScopeUser），不是前端字段清单。 */
const DEFAULT_SCOPE = { system: 'system', user: 'user' } as const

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

/** RFC3339 时间串 → epoch 毫秒；无法解析归 0（空态展示）。 */
function epoch(iso: string | null | undefined): number {
  const parsed = Date.parse(iso ?? '')
  return Number.isFinite(parsed) ? parsed : 0
}

/** 反馈行 wire DTO → account 域投影；附件只透传资源 id，不复制素材元数据。 */
function toFeedbackItem(dto: FeedbackDTO): FeedbackItem {
  return {
    id: dto.id,
    kind: dto.kind,
    status: dto.status as FeedbackItem['status'],
    title: dto.title,
    contact: dto.contact ?? '',
    content: dto.content,
    reply: dto.reply ?? '',
    repliedAt: epoch(dto.replied_at),
    attachmentIds: dto.attachment_resource_ids ?? [],
    createdAt: epoch(dto.created_at),
  }
}

function projectProfile(profile: Awaited<ReturnType<IdentityAdapter['getProfile']>>): AccountProfile {
  return {
    displayName: profile.display_name.trim() || profile.username,
    email: profile.email,
    emailVerified: profile.email_verified,
    avatarUrl: null,
    avatarMode: profile.avatar_mode ?? '',
    avatarPreset: profile.avatar_preset ?? '',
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
    provider: wire.provider,
    enabled: wire.enabled,
    bucket: wire.bucket,
    endpoint: wire.endpoint,
    region: wire.region,
    pathPrefix: wire.path_prefix,
    publicBaseURL: wire.public_base_url,
    cdnBaseURL: wire.cdn_base_url,
    s3Preset: wire.s3_preset,
    pathStyle: wire.path_style,
    credentialConfigured: wire.credential_configured,
    locationID: wire.location_id,
    version: wire.version,
    createdAt: wire.created_at,
    testedAt: wire.tested_at,
    testedDigest: wire.tested_digest,
  }
}

/** OSS 读轴视图（配置 + 修订历史）→ account 域形状。 */
function ossSettingsToDomain(view: UserOSSSettingsView): AccountUserOSSSettings {
  return {
    config: view.config === null ? null : ossConfigToDomain(view.config),
    history: (view.history ?? []).map((item) => ({
      version: item.version,
      provider: item.provider,
      enabled: item.enabled,
      locationID: item.location_id,
      createdAt: item.created_at,
    })),
    allowUserS3: view.allow_user_s3 === true,
  }
}

/** account 域 OSS 草稿 → 保存请求体；凭证成对留空由后端保留既有密封凭证。 */
function ossDraftToRequest(draft: AccountUserOSSDraft): SaveUserOSSRequest {
  return {
    provider: draft.provider,
    enabled: draft.enabled,
    bucket: draft.bucket,
    endpoint: draft.endpoint,
    region: draft.region,
    path_prefix: draft.pathPrefix,
    public_base_url: draft.publicBaseURL,
    cdn_base_url: draft.cdnBaseURL,
    s3_preset: draft.s3Preset,
    path_style: draft.pathStyle,
    access_key_id: draft.accessKeyID,
    secret_access_key: draft.secretAccessKey,
    session_token: draft.sessionToken,
  }
}

/** OSS 自检结论 wire → account 域形状；reason 透传后端稳定判定。 */
function ossProbeToDomain(wire: UserOSSTestResult): AccountUserOSSProbe {
  return {
    ok: wire.ok,
    message: wire.message,
    reason: wire.reason,
    testedAt: wire.tested_at,
    digest: wire.digest,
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

/** feedback 能力包投影 → account 域反馈条目（词表已直接对齐，仅时间转 epoch ms）。 */
function feedbackToDomain(item: CapabilityFeedbackDTO): FeedbackItem {
  return {
    id: item.id,
    category: item.kind,
    title: item.title,
    content: item.content,
    status: item.status as FeedbackStatus,
    reply: item.reply ?? '',
    repliedAt: toEpochMs(item.replied_at),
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
<<<<<<< HEAD
  options: {
    now?: () => number
    redirect?: (url: string) => void
    refreshIdentity?: () => Promise<void>
  } = {},
  feedback: AccountFeedbackCapability = {},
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
        const catalog = await logicalModel.listCatalog()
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
            // 公共目录摘要不下发计价方式；单位回退按次计价，不编造 token / second。
            unit: 'request',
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
        void options.refreshIdentity?.()
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },

    async getAvatarBlob(): Promise<ArrayBuffer | null> {
      try {
        return await identity.getAvatar()
      } catch {
        return null
      }
    },

    async updateAvatar(bytes: Uint8Array): Promise<AccountProfile | null> {
      try {
        await identity.updateAvatar(bytes)
        void options.refreshIdentity?.()
        const profile = await identity.getProfile()
        return projectProfile(profile)
      } catch {
        return null
      }
    },

    async selectAvatarPreset(preset: AvatarPreset): Promise<AccountProfile | null> {
      try {
        const profile = await identity.selectAvatarPreset(preset)
        return projectProfile(profile)
      } catch {
        return null
      }
    },

    async resetAvatar(): Promise<AccountProfile | null> {
      try {
        const profile = await identity.resetAvatar()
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
        availableCredits: microcreditsToCredits(account.available_microcredits),
        reservedCredits: microcreditsToCredits(account.reserved_microcredits),
      }
    },
    async getWalletLedger(query: { limit: number; offset: number }): Promise<WalletLedgerEntry[]> {
      const page = await billing.ledger({ limit: query.limit, offset: query.offset })
      const entries = page.entries ?? []
      return entries.map((entry) => ({
        id: entry.id,
        type: entry.entry_type,
        amountCredits: microcreditsToCredits(entry.amount_microcredits),
        balanceAfterCredits: microcreditsToCredits(entry.available_after_microcredits),
        memo: entry.memo,
        referenceKey: entry.reference_key,
        orderId: entry.order_id,
        createdAt: entry.created_at ? Date.parse(entry.created_at) : 0,
      }))
    },
    async redeemWalletCode(code: string): Promise<AccountWriteResult> {
      try {
        await billing.redeem(code)
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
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

    async getFeedbacks(): Promise<FeedbackItem[]> {
      if (!feedback.myFeedbacks) return fallback.getFeedbacks()
      try {
        const page = await feedback.myFeedbacks({ page: 1, page_size: 100 })
        return (page.items ?? []).map(toFeedbackItem)
      } catch {
        return fallback.getFeedbacks()
      }
    },

    async submitFeedback(draft: AccountFeedbackDraft): Promise<AccountWriteResult> {
      if (!feedback.submitFeedback) return { ok: false, kind: 'unavailable', message: '' }
      try {
        await feedback.submitFeedback({
          title: draft.title,
          content: draft.content,
          kind: draft.kind,
          contact: draft.contact,
          attachment_resource_ids: draft.attachmentIds,
        })
        return { ok: true }
      } catch (err) {
        return failure(err)
      }
    },

    async uploadFeedbackAttachment(file: File) {
      const kind = feedbackAttachmentKind(file)
      if (!kind) {
        return { ok: false, kind: 'validation', message: '' }
      }
      if (!assets.reserve || !assets.uploadChunk || !assets.complete) {
        return { ok: false, kind: 'unavailable', message: '' }
      }
      try {
        const bytes = new Uint8Array(await file.arrayBuffer())
        const totalSize = bytes.length
        const uploadKey = `fb-att-${crypto.randomUUID()}`
        await assets.reserve({ upload_key: uploadKey, total_size: totalSize })
        for (let index = 0; index * FEEDBACK_ATTACHMENT_CHUNK_SIZE < totalSize; index += 1) {
          const start = index * FEEDBACK_ATTACHMENT_CHUNK_SIZE
          const end = Math.min(totalSize, start + FEEDBACK_ATTACHMENT_CHUNK_SIZE)
          await assets.uploadChunk({ uploadKey, totalSize }, index, bytes.subarray(start, end))
        }
        const resource = await assets.complete({
          upload_key: uploadKey,
          total_size: totalSize,
          kind,
        })
        return { ok: true, resourceId: resource.id }
      } catch (err) {
        return failure(err)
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
        const created = await feedback.submitFeedback(
          {
            kind: draft.category,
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
