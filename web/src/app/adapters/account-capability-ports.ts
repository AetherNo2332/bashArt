import type { BillingSelfReadPort } from '@/capabilities/billing'
import type { IdentityAdapter, IdentityError } from '@/capabilities/identity'
import type { PolicySettingsPublicPort } from '@/capabilities/policysettings'
import {
  microcreditsToCredits,
  type AccountFeatureFlags,
  type AccountPorts,
  type AccountProfile,
  type AccountWriteResult,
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
