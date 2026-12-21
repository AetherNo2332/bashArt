import type { BillingSelfReadPort } from '@/capabilities/billing'
import type { IdentityAdapter, IdentityError } from '@/capabilities/identity'
import type {
  LogicalModelCatalogPort,
  LogicalModelDefaultsPort,
  LogicalModelError,
} from '@/capabilities/logicalmodel'
import type { PolicySettingsPublicPort } from '@/capabilities/policysettings'
import {
  microcreditsToCredits,
  type AccountFeatureFlags,
  type AccountPorts,
  type AccountProfile,
  type AccountWriteResult,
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
 * 其余账号能力（偏好 / 模型默认 / 提示词模板 / Agent 记忆 / 反馈 / 推广 / 诊断）在
 * identity 合同无对应端点，保持 fallback（不伪造成功）。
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

export function createAccountCapabilityPorts(
  identity: AccountIdentityCapability,
  billing: AccountBillingCapability,
  policy: AccountPolicyCapability,
  logicalModel: AccountLogicalModelCapability,
  fallback: AccountPorts,
  options: { now?: () => number; redirect?: (url: string) => void } = {},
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
  }
}
